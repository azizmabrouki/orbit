import { Icon } from './Icon.tsx'
import { Tip } from './Tip.tsx'
import { useToast } from './toast.tsx'

/** Copies an image tag. It does nothing where the browser gives no clipboard. */
export function CopyButton({ tag }: { tag: string }) {
  const toast = useToast()
  async function copy() {
    try {
      await navigator.clipboard.writeText(tag)
      toast(`${tag} copied`)
    } catch {
      toast('The tag could not be copied')
    }
  }
  return (
    <Tip content="Copy the tag">
      {() => (
        <button type="button" className="copy" aria-label={`Copy the tag ${tag}`} onClick={() => void copy()}>
          <Icon name="copy" />
        </button>
      )}
    </Tip>
  )
}
