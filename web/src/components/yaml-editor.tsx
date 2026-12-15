import { yaml } from '@codemirror/lang-yaml'
import { EditorView } from '@codemirror/view'
import CodeMirror from '@uiw/react-codemirror'
import { ConfigProvider, theme } from 'antd'
import { useCallback, useLayoutEffect, useMemo, useRef } from 'react'

const nonce = document.querySelector<HTMLElement>('meta[name="mio-styles"]')?.nonce
const setup = { tabSize: 2, autocompletion: false, highlightActiveLine: true, foldGutter: true }

export function YamlEditor({
  value,
  onChange,
  label,
  invalid = false,
  plain = false,
}: {
  value: string
  onChange: (v: string) => void
  label: string
  invalid?: boolean
  plain?: boolean
}) {
  const { componentDisabled } = ConfigProvider.useConfig()
  const { token } = theme.useToken()
  // Keep the editor transaction listener stable as the surrounding form updates.
  const latest = useRef(onChange)
  useLayoutEffect(() => {
    latest.current = onChange
  }, [onChange])
  const update = useCallback((text: string) => latest.current(text), [])
  const extensions = useMemo(
    () => [
      ...(nonce ? [EditorView.cspNonce.of(nonce)] : []),
      ...(plain ? [] : [yaml()]),
      EditorView.contentAttributes.of({
        'aria-label': label,
        'aria-invalid': String(invalid),
        autocapitalize: 'off',
        spellcheck: 'false',
      }),
    ],
    [label, invalid, plain],
  )
  return (
    <CodeMirror
      className="yaml-source"
      value={value}
      onChange={update}
      extensions={extensions}
      readOnly={componentDisabled}
      editable={!componentDisabled}
      basicSetup={setup}
      theme={token.colorBgBase === '#000' ? 'dark' : 'light'}
    />
  )
}
