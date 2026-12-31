import { useData } from '../api/data.tsx'
import { mainEnv, worstStatus, type Application } from '../api/model.ts'
import { lookOf } from '../ui/appLook.ts'
import { Icon, Logo } from '../ui/Icon.tsx'
import { Tip } from '../ui/Tip.tsx'
import { statusName } from '../ui/words.ts'
import { Appearance } from './Appearance.tsx'
import { DataSources, useSourceSummary } from './DataSources.tsx'
import { Popover } from './Popover.tsx'
import { Link, overviewPath, type Route } from './router.tsx'

function AppEntry({ app, route }: { app: Application; route: Route }) {
  const open = route.page === 'overview' && route.app === app.name
  const worst = worstStatus(app.envs)
  const env = app.envs.find((candidate) => candidate.health?.status === worst)
  const name = app.error ? 'Cannot be read' : env?.health ? statusName(env.health) : undefined
  return (
    <li>
      <Tip
        card
        content={
          <>
            <strong>{app.name}</strong>
            <span className="sub">Team {app.team || 'unknown'}</span>
            {app.envs.map((entry) => (
              <span key={entry.env} className="row">
                <span>{entry.env}</span>
                <span>{entry.health ? statusName(entry.health) : 'Checking'}</span>
              </span>
            ))}
          </>
        }
      >
        {(describedBy) => (
          <Link to={overviewPath(app.name, mainEnv(app))} className="nav" aria-describedby={describedBy}>
            <Icon name={lookOf(app.name).icon} />
            <span className="grow">{app.name}</span>
            {worst && (
              <span className={`st ${worst === 'problem' ? 'bad' : worst === 'warning' ? 'warn' : ''}`}>
                <Icon name={worst} />
                <span className="vh">{name}</span>
              </span>
            )}
          </Link>
        )}
      </Tip>
      {open && (
        <ul className="tree">
          {app.envs.map(
            (entry) =>
              entry.env && (
                <li key={entry.env}>
                  <Link
                    to={overviewPath(app.name, entry.env)}
                    className="nav"
                    aria-current={route.env === entry.env ? 'page' : undefined}
                  >
                    {entry.env}
                  </Link>
                </li>
              ),
          )}
        </ul>
      )}
    </li>
  )
}

/** The side menu of a wide screen. */
export function SideMenu({ route }: { route: Route }) {
  const { applications } = useData()
  const summary = useSourceSummary()
  return (
    <nav className="side" aria-label="Main">
      <Link to="/" className="brand">
        <Logo />
        Orbit
      </Link>
      <Link to="/" className="nav" aria-current={route.page === 'home' ? 'page' : undefined}>
        <Icon name="home" />
        All applications
      </Link>
      <Link to="/create" className="nav" aria-current={route.page === 'create' ? 'page' : undefined}>
        <Icon name="plus" />
        Create application
      </Link>
      {applications && applications.length > 0 && (
        <>
          <h2>Applications</h2>
          <ul>
            {applications.map((app) => (
              <AppEntry key={app.name} app={app} route={route} />
            ))}
          </ul>
        </>
      )}
      <div className="foot">
        <Popover
          title="Data sources"
          className="nav"
          button={
            <>
              <Icon name="flow" />
              {summary}
            </>
          }
        >
          <DataSources />
        </Popover>
        <Popover
          title="Appearance"
          className="nav"
          button={
            <>
              <Icon name="sun" />
              Appearance
            </>
          }
        >
          <Appearance />
        </Popover>
      </div>
    </nav>
  )
}

/** The bottom bar of a narrow screen. */
export function BottomBar({ route }: { route: Route }) {
  return (
    <nav className="bar-nav" aria-label="Main, bottom">
      <Link to="/" aria-current={route.page === 'home' || route.page === 'overview' ? 'page' : undefined}>
        <Icon name="home" />
        Applications
      </Link>
      <Link to="/create" aria-current={route.page === 'create' ? 'page' : undefined}>
        <Icon name="plus" />
        Create
      </Link>
      <Popover
        title="More"
        className="more"
        button={
          <>
            <Icon name="more" />
            More
          </>
        }
      >
        <h3>Data sources</h3>
        <DataSources />
        <h3>Appearance</h3>
        <Appearance />
      </Popover>
    </nav>
  )
}
