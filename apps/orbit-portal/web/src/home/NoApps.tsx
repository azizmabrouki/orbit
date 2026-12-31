import { Link } from '../shell/router.tsx'

/** What happens to a new application, shown while there is none. */
export function NoApps() {
  return (
    <section className="card">
      <h2>Your first application</h2>
      <ol className="steps">
        <li>
          <strong>Fill in the form</strong>
          <span className="sub">A name, an image and a port are enough.</span>
        </li>
        <li>
          <strong>Merge the pull request</strong>
          <span className="sub">You see every file before anything changes.</span>
        </li>
        <li>
          <strong>Argo CD deploys it</strong>
          <span className="sub">A few minutes later it appears here, with its status and its numbers.</span>
        </li>
      </ol>
      <Link to="/create" className="pill solid">
        Create application
      </Link>
    </section>
  )
}
