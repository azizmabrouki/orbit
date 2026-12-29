package main

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

// files builds an in-memory gitops/apps directory from path → content.
func files(contents map[string]string) fstest.MapFS {
	fsys := fstest.MapFS{}
	for name, content := range contents {
		fsys[name] = &fstest.MapFile{Data: []byte(content)}
	}
	return fsys
}

func TestReadCatalog(t *testing.T) {
	apps := files(map[string]string{
		// Fields the portal does not use must not matter.
		"shop/orbit.yaml":       "name: shop\nteam: web\nservice:\n  port: 8080\n",
		"shop/env/dev.yaml":     "image:\n  tag: \"2d758b8\"\nreplicas: 1\n",
		"shop/env/prod.yaml":    "image:\n  tag: \"4fac383\"\n",
		"shop/env/preview.yaml": "image:\n  tag: \"aaaaaaa\"\n",
		"billing/orbit.yaml":    "name: billing\nteam: payments\n",
		"billing/env/dev.yaml":  "image:\n  tag: \"1234567\"\n",
		"README.md":             "not an application",
		"notes/README.md":       "not an application either",
	})

	got, err := readCatalog(apps)
	if err != nil {
		t.Fatal(err)
	}
	want := []app{
		{Name: "billing", Team: "payments", Tags: map[string]string{"dev": "1234567"}},
		{Name: "shop", Team: "web", Tags: map[string]string{
			"dev": "2d758b8", "prod": "4fac383", "preview": "aaaaaaa",
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestRouteOfAnEnvironment(t *testing.T) {
	const on, off = "route:\n  enabled: true\n", "route:\n  enabled: false\n"
	const team, image = "team: web\n", "image:\n  tag: \"2d758b8\"\n"
	tests := []struct {
		name, manifest, env string
		want                bool
	}{
		{"nowhere", team, image, false},
		{"in the manifest", team + on, image, true},
		{"in the environment", team, image + on, true},
		{"off in the environment", team + on, image + off, false},
		{"an environment that says nothing about it", team + on, image + "route: {}\n", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := readCatalog(files(map[string]string{"shop/orbit.yaml": tt.manifest, "shop/env/dev.yaml": tt.env}))
			if err != nil || got[0].Error != "" {
				t.Fatal(err, got)
			}
			if got[0].routed["dev"] != tt.want {
				t.Errorf("routed %t, want %t", got[0].routed["dev"], tt.want)
			}
		})
	}
}

func TestBrokenAppDoesNotHideTheOthers(t *testing.T) {
	const good = "team: web\n"
	tests := []struct {
		name    string
		files   map[string]string
		wantErr string
	}{
		{"no orbit.yaml", map[string]string{"bad/env/dev.yaml": "image:\n  tag: \"2d758b8\"\n"}, "bad/orbit.yaml"},
		{"invalid YAML", map[string]string{"bad/orbit.yaml": "team: [web\n"}, "bad/orbit.yaml"},
		{"no team", map[string]string{"bad/orbit.yaml": "name: bad\n"}, "bad/orbit.yaml: team is missing"},
		{"invalid environment", map[string]string{"bad/orbit.yaml": good, "bad/env/dev.yaml": "image: [\n"}, "bad/env/dev.yaml"},
		{"no image tag", map[string]string{"bad/orbit.yaml": good, "bad/env/dev.yaml": "replicas: 1\n"}, "image.tag is missing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.files["good/orbit.yaml"] = good
			got, err := readCatalog(files(tt.files))
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 2 {
				t.Fatalf("got %d applications, want 2: %+v", len(got), got)
			}
			if !strings.Contains(got[0].Error, tt.wantErr) {
				t.Errorf("bad: error %q does not contain %q", got[0].Error, tt.wantErr)
			}
			if got[1].Error != "" {
				t.Errorf("good: unexpected error %q", got[1].Error)
			}
		})
	}
}

func TestMissingDirectoryIsAnError(t *testing.T) {
	if _, err := readCatalog(os.DirFS("does-not-exist")); err == nil {
		t.Error("want an error, not an empty catalogue")
	}
}

// The repository's own manifests must be readable, so a change to their
// format cannot break the portal unnoticed.
func TestRepositoryManifests(t *testing.T) {
	got, err := readCatalog(os.DirFS("../../gitops/apps"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatal("no applications found")
	}
	for _, a := range got {
		if a.Error != "" {
			t.Errorf("%s: %s", a.Name, a.Error)
		}
	}
}
