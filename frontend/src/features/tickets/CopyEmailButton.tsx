import { Check, Copy } from 'lucide-react'
import { useEffect, useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'

export function CopyEmailButton({ email }: { email: string }) {
  const [copied, setCopied] = useState(false)

  useEffect(() => {
    if (!copied) return
    const timer = setTimeout(() => setCopied(false), 2000)
    return () => clearTimeout(timer)
  }, [copied])

  async function copy() {
    try {
      // Pages not served over HTTPS or localhost have no clipboard, so this also falls into catch.
      await navigator.clipboard.writeText(email)
      setCopied(true)
    } catch {
      toast.error('Không sao chép được email. Hãy bôi đen để sao chép.')
    }
  }

  return (
    <span className="relative shrink-0">
      <Button variant="ghost" size="icon" aria-label="Sao chép email" title="Sao chép email" onClick={copy}>
        {copied ? <Check className="size-4 text-primary" /> : <Copy className="size-4" />}
      </Button>
      <span role="status" className="absolute top-full right-0 text-xs whitespace-nowrap text-primary">
        {copied && 'Đã sao chép'}
      </span>
    </span>
  )
}
