import { Code } from '@connectrpc/connect'
import { useMutation } from '@tanstack/react-query'
import {
  ArchiveIcon,
  DownloadIcon,
  KeyRoundIcon,
  MonitorIcon,
  MoonIcon,
  PaletteIcon,
  SunIcon,
  UploadIcon,
} from 'lucide-react'
import { useRef, useState, type FormEvent } from 'react'
import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'

import { Button } from '@/components/ui/button'
import { confirm } from '@/components/ui/confirm'
import {
  Cancel,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  useHold,
} from '@/components/ui/dialog'
import { Field, useRefusal } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Item, Items } from '@/components/ui/item'
import { Segmented, type Option } from '@/components/ui/menu'
import { api, isCode, errorMessage } from '@/lib/api'
import { complain } from '@/lib/complain'
import { knownSession, queryClient } from '@/lib/query'
import { setTheme, useTheme, type Theme } from '@/lib/theme'
import { unloadProfile } from '@/store/editor'

import { Sessions } from './sessions'

const THEMES: Option<Theme>[] = [
  { value: 'system', label: '跟随系统', icon: <MonitorIcon /> },
  { value: 'light', label: '浅色', icon: <SunIcon /> },
  { value: 'dark', label: '深色', icon: <MoonIcon /> },
]

function Appearance() {
  const theme = useTheme((s) => s.theme)
  return (
    <Item
      icon={PaletteIcon}
      name="外观"
      detail="仅对当前浏览器生效"
      actions={
        <Segmented
          aria-label="外观"
          value={theme}
          onChange={setTheme}
          options={THEMES}
          className="max-sm:[&_span]:sr-only"
        />
      }
    />
  )
}

interface PasswordErrors {
  current?: string
  next?: string
  again?: string
}

function PasswordForm({ onDone }: { onDone: () => void }) {
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [again, setAgain] = useState('')
  const [errors, setErrors] = useState<PasswordErrors>({})
  const { around, refuse } = useRefusal<HTMLFormElement>()

  const change = useMutation({
    mutationFn: () => api.changePassword(current, next),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['sessions'] })
      void queryClient.invalidateQueries({ queryKey: ['mcp-keys'] })
      toast.success('已修改密码')
    },
    onError: (err) => {
      const message = errorMessage(err)
      if (isCode(err, Code.ResourceExhausted) || isCode(err, Code.PermissionDenied)) {
        setErrors({ current: message })
      } else if (isCode(err, Code.InvalidArgument)) setErrors({ next: message })
      else toast.error(message)
      refuse()
    },
  })
  useHold(change.isPending)

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const found: PasswordErrors = {}
    // Characters as the server counts them (code points).
    const length = Array.from(next).length
    if (length < 8 || length > 128 || !next.trim()) {
      found.next = '新密码需要 8 到 128 个字符，不能全是空白'
    } else if (next === current) found.next = '新密码不能与当前密码相同'
    if (!found.next && again !== next) found.again = '两次输入的新密码不一致'
    setErrors(found)
    if (Object.keys(found).length === 0) change.mutate(undefined, { onSuccess: onDone })
    else refuse()
  }

  const fields = [
    {
      key: 'current',
      label: '当前密码',
      hint: `忘记密码时，在服务器上运行 ${knownSession()?.resetCommand}`,
      value: current,
      set: setCurrent,
    },
    { key: 'next', label: '新密码', hint: '8 到 128 个字符', value: next, set: setNext },
    { key: 'again', label: '确认新密码', value: again, set: setAgain },
  ] as const

  return (
    <form ref={around} className="grid gap-4" onSubmit={submit}>
      {fields.map(({ key, label, value, set, ...rest }) => (
        <Field
          key={key}
          label={label}
          error={errors[key]}
          hint={'hint' in rest ? rest.hint : undefined}
        >
          <Input
            type="password"
            autoFocus={key === 'current'}
            autoComplete={key === 'current' ? 'current-password' : 'new-password'}
            value={value}
            onChange={(e) => {
              set(e.target.value)
              setErrors((errors) => ({ ...errors, [key]: undefined }))
            }}
          />
        </Field>
      ))}
      <DialogFooter>
        <Cancel />
        <Button type="submit" pending={change.isPending} disabled={!current || !next || !again}>
          修改密码
        </Button>
      </DialogFooter>
    </form>
  )
}

function Password() {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Item
        icon={KeyRoundIcon}
        name="管理员密码"
        actions={
          <Button variant="outline" size="sm" onClick={() => setOpen(true)}>
            修改密码
          </Button>
        }
      />
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="max-w-sm">
          <DialogHeader>
            <DialogTitle>修改密码</DialogTitle>
            <DialogDescription>其他浏览器将退出登录，Agent 需要重新添加。</DialogDescription>
          </DialogHeader>
          <PasswordForm onDone={() => setOpen(false)} />
        </DialogContent>
      </Dialog>
    </>
  )
}

function Backup() {
  const input = useRef<HTMLInputElement>(null)
  const restore = useMutation({
    mutationFn: (file: File) => api.restoreBackup(file),
    onSuccess: (counts) => {
      // What was being edited is replaced too.
      unloadProfile()
      void queryClient.invalidateQueries()
      toast.success('已从备份恢复', {
        description: `${counts.profiles} 份配置、${counts.sources} 个节点来源、${counts.ruleSets} 个规则集、${counts.devices} 台设备${counts.shares > 0 ? `、${counts.shares} 个分享` : ''}`,
      })
      navigate('/')
    },
    onError: complain,
  })

  const pick = async (file: File | undefined) => {
    if (input.current) input.current.value = ''
    if (!file) return
    const ok = await confirm({
      title: '从备份恢复？',
      description: (
        <>
          将使用
          <span className="font-medium break-all text-foreground">“{file.name}”</span>
          中的内容替换现有的全部配置、节点库、规则库、设备和分享，且无法撤销。如需保留现有内容，请先下载备份。
        </>
      ),
      confirm: '替换并恢复',
      destructive: true,
    })
    if (ok) restore.mutate(file)
  }

  return (
    <Item
      icon={ArchiveIcon}
      name="备份"
      detail="全部配置、历史版本、节点库、规则库、设备和分享，不含管理员密码和 Agent。包含节点密码，请妥善保管"
      stacked
      actions={
        <div className="flex items-center gap-2">
          <Button variant="outline" size="sm" asChild>
            <a href="/api/backup" download>
              <DownloadIcon />
              下载
            </a>
          </Button>
          <Button
            variant="outline"
            size="sm"
            pending={restore.isPending}
            onClick={() => input.current?.click()}
          >
            <UploadIcon />
            恢复
          </Button>
          <input
            ref={input}
            type="file"
            aria-label="备份文件"
            accept=".sqlite"
            className="hidden"
            onChange={(e) => void pick(e.target.files?.[0])}
          />
        </div>
      }
    />
  )
}

export function GeneralSettings() {
  return (
    <>
      <Items>
        <Appearance />
        <Password />
        <Backup />
      </Items>
      <Sessions />
    </>
  )
}
