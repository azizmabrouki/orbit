package main

import (
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"
)

// app is one application as Git describes it: the desired state, not what is
// running in the cluster.
type app struct {
	Name string `json:"name"`
	Team string `json:"team"`
	// Tags maps an environment to its image tag. An environment without a
	// file in env/ has no entry.
	Tags map[string]string `json:"tags"`
	// routed holds the environments where Git asks for a route.
	routed map[string]bool
	// Error says why the application's files could not be read, if so.
	Error string `json:"error,omitempty"`
}

// routeValues is the chart's route section. Without it there is no route.
type routeValues struct {
	Enabled bool `yaml:"enabled"`
}

// readCatalog reads every application in apps, the gitops/apps directory,
// sorted by name. It returns an error only when the directory itself cannot
// be read; a broken manifest is reported on its own application, so the
// others still show.
func readCatalog(apps fs.FS) ([]app, error) {
	// fs.Glob ignores read errors, so a missing directory would look empty.
	if _, err := fs.ReadDir(apps, "."); err != nil {
		return nil, err
	}

	// An application is a directory with a manifest or an environment file.
	// Argo CD deploys one Application per environment file.
	names := map[string]bool{}
	for _, pattern := range []string{"*/orbit.yaml", "*/env/*.yaml"} {
		found, err := fs.Glob(apps, pattern)
		if err != nil {
			return nil, err
		}
		for _, file := range found {
			name, _, _ := strings.Cut(file, "/")
			names[name] = true
		}
	}

	catalog := []app{} // not nil, so that no applications encodes as []
	for _, name := range slices.Sorted(maps.Keys(names)) {
		catalog = append(catalog, readApp(apps, name))
	}
	return catalog, nil
}

// readApp reads orbit.yaml and env/*.yaml of the application in directory
// name. The directory is also what names its Argo CD Applications. It stops at
// the first problem and keeps what it has read so far.
func readApp(apps fs.FS, name string) app {
	a := app{Name: name, Tags: map[string]string{}}

	// Only the fields the page shows. The chart's values.schema.json is the
	// contract, and CI checks every manifest against it.
	var manifest struct {
		Team  string      `yaml:"team"`
		Route routeValues `yaml:"route"`
	}
	if err := readYAML(apps, path.Join(name, "orbit.yaml"), &manifest); err != nil {
		a.Error = err.Error()
		return a
	}
	if manifest.Team == "" {
		a.Error = path.Join(name, "orbit.yaml") + ": team is missing"
		return a
	}
	a.Team = manifest.Team

	envFiles, err := fs.Glob(apps, path.Join(name, "env", "*.yaml"))
	if err != nil {
		a.Error = err.Error()
		return a
	}
	for _, file := range envFiles {
		// An environment's file wins over the manifest.
		values := struct {
			Route routeValues `yaml:"route"`
			Image struct {
				Tag string `yaml:"tag"`
			} `yaml:"image"`
		}{Route: manifest.Route}
		if err := readYAML(apps, file, &values); err != nil {
			a.Error = err.Error()
			return a
		}
		if values.Image.Tag == "" {
			a.Error = file + ": image.tag is missing"
			return a
		}
		env := strings.TrimSuffix(path.Base(file), ".yaml")
		a.Tags[env] = values.Image.Tag
		if values.Route.Enabled {
			if a.routed == nil {
				a.routed = map[string]bool{}
			}
			a.routed[env] = true
		}
	}
	return a
}

func readYAML(fsys fs.FS, file string, out any) error {
	data, err := fs.ReadFile(fsys, file)
	if err != nil {
		return err // already names the file
	}
	if err := yaml.Load(data, out); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}
