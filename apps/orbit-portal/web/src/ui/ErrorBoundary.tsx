import { Component, type ReactNode } from 'react'

type Props = { what: string; children: ReactNode }

/** Keeps a part that fails to draw from taking the rest of the page with it. */
export class ErrorBoundary extends Component<Props, { failed: boolean }> {
  state = { failed: false }

  static getDerivedStateFromError() {
    return { failed: true }
  }

  render() {
    if (!this.state.failed) {
      return this.props.children
    }
    return (
      <div className="card none" role="alert">
        <p>
          <strong>This part stopped working.</strong>
        </p>
        <p className="sub">{this.props.what} is missing. The rest of the page works.</p>
        <button type="button" className="pill" onClick={() => this.setState({ failed: false })}>
          Load this part again
        </button>
      </div>
    )
  }
}
