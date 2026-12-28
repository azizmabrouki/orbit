import { useEffect, useRef, useState, type ReactNode, type SubmitEvent } from 'react'
import { createApp, type CreateResult, type FieldName } from './api.ts'

// One value, so the form cannot be sending and showing an answer at once.
type State =
  /** again: a new form, after an answer. */
  | { kind: 'idle'; again?: boolean }
  | { kind: 'sending' }
  | { kind: 'no answer' }
  | CreateResult

/**
 * The form that asks for a new application in dev. It does not check the
 * values itself: the server does, against the Golden Path contract, and its
 * errors are shown next to their fields.
 */
export function CreateAppForm() {
  const [state, setState] = useState<State>({ kind: 'idle' })
  const form = useRef<HTMLFormElement>(null)
  const outcome = useRef<HTMLDivElement>(null)

  // Move to what needs attention: the first wrong field, or the answer.
  useEffect(() => {
    const wrong = form.current?.querySelector<HTMLElement>('[aria-invalid="true"]')
    ;(wrong ?? outcome.current)?.focus()
  }, [state])

  async function submit(event: SubmitEvent<HTMLFormElement>) {
    event.preventDefault()
    const data = new FormData(event.currentTarget)
    const text = (name: FieldName) => String(data.get(name) ?? '').trim()
    const port = text('port')
    setState({ kind: 'sending' })
    try {
      setState(
        await createApp({
          name: text('name'),
          team: text('team'),
          image: text('image'),
          tag: text('tag'),
          port: /^\d+$/.test(port) ? Number(port) : port,
          size: text('size'),
          route: data.has('route'),
        }),
      )
    } catch {
      setState({ kind: 'no answer' })
    }
  }

  if (state.kind === 'created') {
    return (
      <div className="outcome" ref={outcome} tabIndex={-1} role="status">
        <p>
          <a href={state.url}>Pull request #{state.number}</a> is open.
        </p>
        <p>
          Its checks run now. Once they pass and a person merges it, Argo CD deploys the application
          to dev within about 3 minutes.
        </p>
        <button type="button" onClick={() => setState({ kind: 'idle', again: true })}>
          Create another
        </button>
      </div>
    )
  }

  const errors = state.kind === 'invalid' ? state.fields : {}
  return (
    // noValidate: the browser's own messages would hide the server's.
    <form ref={form} onSubmit={submit} noValidate autoComplete="off">
      <p>
        Opens a pull request that adds the application to dev. A person reviews and merges it. The
        portal does not check that the image exists.
      </p>
      <Field name="name" label="Name" error={errors.name}
        hint="Lowercase letters, digits and -, starting with a letter, at most 40 characters.">
        {/* The button that opened this form again is gone: focus goes here. */}
        {(props) => (
          <input {...props} {...plainText} required autoFocus={state.kind === 'idle' && state.again} />
        )}
      </Field>
      <Field name="team" label="Team" error={errors.team}
        hint="The owning team, in the same format, at most 63 characters.">
        {(props) => <input {...props} {...plainText} required />}
      </Field>
      <Field name="image" label="Image" error={errors.image}
        hint="A public repository without a tag, such as ghcr.io/owner/app.">
        {(props) => <input {...props} {...plainText} required />}
      </Field>
      <Field name="tag" label="Tag" error={errors.tag}
        hint="The Git commit SHA the image was built from: 7 to 40 lowercase hex characters.">
        {(props) => <input {...props} {...plainText} required />}
      </Field>
      <Field name="port" label="Port" error={errors.port}
        hint="The port the container listens on: 1024 to 65535, except 9090, the metrics port.">
        {(props) => <input {...props} {...plainText} inputMode="numeric" defaultValue="8080" />}
      </Field>
      <Field name="size" label="Size" error={errors.size}
        hint="Memory limit: small 128Mi, medium 256Mi, large 512Mi.">
        {(props) => (
          <select {...props} defaultValue="small">
            <option>small</option>
            <option>medium</option>
            <option>large</option>
          </select>
        )}
      </Field>
      <Field name="route" label="Reachable from outside the cluster" error={errors.route}
        hint="Adds a route through the Gateway, with the host name <name>.dev.<base domain>.">
        {(props) => <input {...props} type="checkbox" />}
      </Field>

      {(state.kind === 'failed' || state.kind === 'no answer') && (
        <div className="outcome problem" ref={outcome} tabIndex={-1} role="alert">
          {state.kind === 'failed' ? (
            <p>
              Not completed: {state.error}.{' '}
              {state.url && <a href={state.url}>See the pull request</a>}
            </p>
          ) : (
            <p>
              The portal did not answer, so the pull request may or may not be open. You can send the
              form again: an application never gets a second pull request.
            </p>
          )}
        </div>
      )}
      <button type="submit" disabled={state.kind === 'sending'}>
        {state.kind === 'sending' ? 'Opening the pull request…' : 'Open pull request'}
      </button>
    </form>
  )
}

// Names and addresses, not prose: no correction, no capital letters.
const plainText = { type: 'text', spellCheck: false, autoCapitalize: 'none' } as const

type ControlProps = {
  id: string
  name: FieldName
  'aria-describedby': string
  'aria-invalid': boolean
}

/** A label, a control, its hint and, if the server refused the value, why. */
function Field({ name, label, hint, error, children }: {
  name: FieldName
  label: string
  hint: string
  error: string | undefined
  children: (props: ControlProps) => ReactNode
}) {
  const id = `create-${name}`
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      {children({
        id,
        name,
        'aria-describedby': error ? `${id}-error ${id}-hint` : `${id}-hint`,
        'aria-invalid': error !== undefined,
      })}
      {error && (
        <p id={`${id}-error`} className="problem">
          {label} {error}.
        </p>
      )}
      <p id={`${id}-hint`} className="hint">
        {hint}
      </p>
    </div>
  )
}
