import { Dialog } from '@/components/ui/dialog'
import { Kbd } from '@/components/ui/kbd'
import { MOD_KEY } from '@/lib/platform'

const SHORTCUTS: [string[], string][] = [
  [[MOD_KEY, 'K'], 'Tìm nhanh'],
  [['J'], 'Ticket sau'],
  [['K'], 'Ticket trước'],
  [['/'], 'Tìm trong danh sách'],
  [['R'], 'Trả lời'],
  [[MOD_KEY, 'Enter'], 'Gửi trả lời'],
  [['?'], 'Bảng phím tắt'],
]

export function ShortcutsDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange} title="Phím tắt">
      <dl className="overflow-y-auto px-4 py-2">
        {SHORTCUTS.map(([keys, label]) => (
          <div key={label} className="flex h-9 items-center justify-between gap-4 border-b last:border-b-0">
            <dt>{label}</dt>
            <dd className="flex gap-1">
              {keys.map((key) => (
                <Kbd key={key}>{key}</Kbd>
              ))}
            </dd>
          </div>
        ))}
      </dl>
    </Dialog>
  )
}
