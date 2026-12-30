import { closeBrackets } from '@codemirror/autocomplete'
import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands'
import { yaml } from '@codemirror/lang-yaml'
import {
  bracketMatching,
  foldGutter,
  foldKeymap,
  HighlightStyle,
  indentOnInput,
  syntaxHighlighting,
} from '@codemirror/language'
import { lintGutter, setDiagnostics, type Diagnostic as CMDiagnostic } from '@codemirror/lint'
import { diff, unifiedMergeView } from '@codemirror/merge'
import {
  highlightSelectionMatches,
  openSearchPanel,
  search,
  searchKeymap,
} from '@codemirror/search'
import { Compartment, EditorState, type Extension } from '@codemirror/state'
import {
  drawSelection,
  EditorView,
  highlightActiveLine,
  highlightActiveLineGutter,
  keymap,
  lineNumbers,
  placeholder as placeholderExt,
} from '@codemirror/view'
import { tags as t } from '@lezer/highlight'
import { useEffect, useRef } from 'react'

import { cn } from '@/lib/utils'
import { unix } from '@/lib/yaml/doc'

const theme = EditorView.theme({
  '&': {
    fontSize: '12.5px',
    height: '100%',
    backgroundColor: 'var(--card)',
    color: 'var(--foreground)',
  },
  '&.cm-focused': { outline: 'none' },
  '.cm-scroller': { fontFamily: 'var(--font-mono)', lineHeight: '1.65' },
  '.cm-content': { caretColor: 'var(--brand)', paddingBlock: '8px' },
  '.cm-cursor': { borderLeftColor: 'var(--brand)', borderLeftWidth: '2px' },
  '.cm-gutters': {
    backgroundColor: 'var(--card)',
    color: 'var(--muted-foreground)',
    border: 'none',
  },
  '.cm-activeLineGutter': { backgroundColor: 'transparent', color: 'var(--foreground)' },
  '.cm-activeLine': { backgroundColor: 'color-mix(in oklch, var(--muted) 55%, transparent)' },
  '&.cm-focused .cm-selectionBackground, .cm-selectionBackground, ::selection': {
    backgroundColor: 'color-mix(in oklch, var(--brand) 20%, transparent) !important',
  },
  '.cm-selectionMatch': {
    backgroundColor: 'color-mix(in oklch, var(--highlight) 70%, transparent)',
  },
  '.cm-foldPlaceholder': {
    backgroundColor: 'var(--muted)',
    border: 'none',
    color: 'var(--muted-foreground)',
  },
  '.cm-panels': {
    backgroundColor: 'var(--popover)',
    color: 'var(--foreground)',
    borderColor: 'var(--border)',
  },
  '.cm-panels.cm-panels-top': { borderBottom: '1px solid var(--border)' },
  '.cm-search': { fontFamily: 'var(--font-sans)', fontSize: '13px', padding: '6px 8px' },
  '.cm-textfield': {
    backgroundColor: 'var(--card)',
    border: '1px solid var(--input)',
    borderRadius: '6px',
    padding: '2px 6px',
  },
  '.cm-button': {
    backgroundImage: 'none',
    backgroundColor: 'var(--secondary)',
    border: '1px solid var(--border)',
    borderRadius: '6px',
  },
  '.cm-tooltip': {
    backgroundColor: 'var(--popover)',
    border: '1px solid var(--border)',
    borderRadius: '8px',
    overflow: 'hidden',
  },
  '.cm-diagnostic': { fontFamily: 'var(--font-sans)', fontSize: '12.5px', padding: '4px 8px' },
  '.cm-diagnostic-error': { borderLeftColor: 'var(--destructive)' },
  '.cm-diagnostic-warning': { borderLeftColor: 'var(--warning)' },
  '.cm-lintRange-error': {
    backgroundImage: 'none',
    textDecoration: 'underline wavy var(--destructive)',
    textUnderlineOffset: '3px',
  },
  '.cm-lintRange-warning': { backgroundImage: 'none' },
  // Unified diff: quiet tinted lines instead of the default underlines.
  '.cm-changedLine': {
    backgroundColor: 'color-mix(in oklch, var(--success) 8%, transparent) !important',
  },
  '.cm-changedText': {
    background: 'color-mix(in oklch, var(--success) 14%, transparent) !important',
    borderRadius: '2px',
  },
  '.cm-deletedChunk': {
    backgroundColor: 'color-mix(in oklch, var(--destructive) 6%, transparent) !important',
    paddingLeft: '0 !important',
  },
  '.cm-deletedChunk .cm-deletedLine': { paddingInline: '6px 0' },
  '.cm-deletedChunk .cm-deletedText': {
    background: 'color-mix(in oklch, var(--destructive) 12%, transparent) !important',
    borderRadius: '2px',
  },
  '.cm-changeGutter': { width: '2px', paddingLeft: '0' },
  '.cm-changedLineGutter': { background: 'var(--success) !important' },
  '.cm-deletedLineGutter': { background: 'var(--destructive) !important' },
  '.cm-collapsedLines': {
    background: 'var(--muted) !important',
    color: 'var(--muted-foreground) !important',
    fontFamily: 'var(--font-sans)',
    fontSize: '12px',
    padding: '3px 12px !important',
  },
  '.cm-collapsedLines:before, .cm-collapsedLines:after': { content: 'none !important' },
})

const phrases = EditorState.phrases.of({
  Find: '查找',
  Replace: '替换',
  next: '下一个',
  previous: '上一个',
  all: '全部',
  'match case': '区分大小写',
  regexp: '正则',
  'by word': '全词',
  replace: '替换',
  'replace all': '全部替换',
  close: '关闭',
  'Go to line': '跳转到行',
  go: '跳转',
  'current match': '当前匹配',
  'on line': '位于第',
  'replaced $ matches': '已替换 $ 处',
  'replaced match on line $': '已替换第 $ 行的匹配',
  'Folded lines': '已折叠',
  'Unfolded lines': '已展开',
  to: '至',
  'folded code': '折叠的内容',
  unfold: '展开',
  'Fold line': '折叠',
  'Unfold line': '展开',
  '$ unchanged lines': '$ 行未改动',
  '$ more lines': '还有 $ 行',
  Diagnostics: '问题',
  'No diagnostics': '没有问题',
  'Selection deleted': '已删除选中内容',
  'Control character': '控制字符',
})

const highlight = HighlightStyle.define([
  { tag: [t.propertyName, t.definition(t.propertyName)], color: 'var(--syntax-key)' },
  { tag: t.comment, color: 'var(--muted-foreground)', fontStyle: 'italic' },
  { tag: [t.string, t.special(t.string), t.regexp], color: 'var(--syntax-string)' },
  { tag: [t.number, t.bool, t.null, t.atom], color: 'var(--syntax-number)' },
  { tag: [t.keyword, t.typeName, t.labelName], color: 'var(--syntax-keyword)' },
  { tag: [t.punctuation, t.separator, t.bracket], color: 'var(--muted-foreground)' },
  { tag: t.invalid, color: 'var(--destructive)' },
])

export interface LineDiagnostic {
  line: number
  level: 'error' | 'warning'
  message: string
}

function toCM(state: EditorState, list: LineDiagnostic[]): CMDiagnostic[] {
  const out: CMDiagnostic[] = []
  for (const d of list) {
    if (d.line < 1 || d.line > state.doc.lines) continue
    const line = state.doc.line(d.line)
    const start = line.from + (line.text.length - line.text.trimStart().length)
    out.push({ from: start, to: Math.max(start, line.to), severity: d.level, message: d.message })
  }
  return out
}

/** Replaces only what is different, so the cursor and what is folded stay as they are. */
function syncValue(view: EditorView, value: string) {
  const current = view.state.doc.toString()
  const next = unix(value)
  if (current === next) return
  view.dispatch({
    // Whatever is hard to tell apart is replaced as a whole, not to keep anyone waiting.
    changes: diff(current, next, { scanLimit: 500, timeout: 50 }).map((c) => ({
      from: c.fromA,
      to: c.toA,
      insert: next.slice(c.fromB, c.toB),
    })),
    userEvent: 'external',
  })
}

export interface CodeEditorProps {
  value: string
  /** What the text is, for those who cannot see where it stands. */
  label: string
  language?: 'yaml' | 'javascript' | 'text'
  onChange?: (value: string) => void
  readOnly?: boolean
  diagnostics?: LineDiagnostic[]
  onUndo?: () => void
  onRedo?: () => void
  /** Show this text as the old side of a unified diff. */
  original?: string | undefined
  className?: string
  placeholder?: string
  /** Breaks lines that are too long. */
  wrap?: boolean
  /** Moves the cursor to this line when it changes. */
  focusLine?: { line: number; nonce: number } | null
  /** How often the search was asked for, which opens each time. */
  searches?: number
}

export function CodeEditor({
  value,
  label,
  language = 'yaml',
  onChange,
  readOnly = false,
  diagnostics,
  onUndo,
  onRedo,
  original,
  className,
  placeholder,
  wrap = false,
  focusLine,
  searches = 0,
}: CodeEditorProps) {
  const host = useRef<HTMLDivElement>(null)
  const view = useRef<EditorView | null>(null)
  const handlers = useRef({ onChange, onUndo, onRedo })
  handlers.current = { onChange, onUndo, onRedo }
  // What is folded away in a comparison is right for the two texts it began with.
  const compared = readOnly && original !== undefined ? value : undefined

  useEffect(() => {
    // Editors without undo handlers (sheets, dialogs) keep their own history.
    const own = !handlers.current.onUndo && !handlers.current.onRedo
    const undoKeys = own
      ? historyKeymap
      : [
          { key: 'Mod-z', run: () => (handlers.current.onUndo?.(), true), preventDefault: true },
          {
            key: 'Mod-Shift-z',
            run: () => (handlers.current.onRedo?.(), true),
            preventDefault: true,
          },
          { key: 'Mod-y', run: () => (handlers.current.onRedo?.(), true), preventDefault: true },
        ]
    const grammar = new Compartment()
    const extensions: Extension[] = [
      ...(own ? [history()] : []),
      theme,
      phrases,
      syntaxHighlighting(highlight),
      grammar.of(language === 'yaml' ? yaml() : []),
      drawSelection(),
      highlightActiveLine(),
      highlightSelectionMatches(),
      bracketMatching(),
      closeBrackets(),
      indentOnInput(),
      search({ top: true }),
      EditorState.tabSize.of(2),
      lineNumbers(),
      highlightActiveLineGutter(),
      foldGutter(),
      lintGutter(),
      EditorState.readOnly.of(readOnly),
      EditorView.editable.of(!readOnly),
      // Text that cannot be edited is still scrolled and searched with the keyboard.
      EditorView.contentAttributes.of({ 'aria-label': label, tabindex: '0' }),
      keymap.of([
        ...undoKeys,
        indentWithTab,
        ...searchKeymap,
        ...foldKeymap,
        // This one is for the form that an editor is in.
        ...defaultKeymap.filter(({ key }) => key !== 'Mod-Enter'),
      ]),
      EditorView.updateListener.of((u) => {
        if (u.docChanged && !u.transactions.some((tr) => tr.isUserEvent('external'))) {
          handlers.current.onChange?.(u.state.doc.toString())
        }
      }),
    ]
    if (placeholder) extensions.push(placeholderExt(placeholder))
    if (wrap) extensions.push(EditorView.lineWrapping)
    if (original !== undefined) {
      extensions.push(
        unifiedMergeView({
          original,
          mergeControls: false,
          highlightChanges: true,
          gutter: true,
          syntaxHighlightDeletions: true,
          collapseUnchanged: { margin: 3, minSize: 6 },
        }),
      )
    }
    const v = new EditorView({
      state: EditorState.create({ doc: value, extensions }),
      parent: host.current!,
    })
    view.current = v
    if (language === 'javascript') {
      void import('@codemirror/lang-javascript').then(
        ({ javascript }) => {
          if (view.current === v) v.dispatch({ effects: grammar.reconfigure(javascript()) })
        },
        // It takes no colours to write in it.
        () => {},
      )
    }
    return () => {
      v.destroy()
      view.current = null
    }
    // The editor is rebuilt only for something else to compare.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [original, compared, language])

  useEffect(() => {
    if (view.current) syncValue(view.current, value)
  }, [value])

  useEffect(() => {
    const v = view.current
    if (!v) return
    v.dispatch(setDiagnostics(v.state, toCM(v.state, diagnostics ?? [])))
    // Those of the first effect, as a new editor has none.
  }, [diagnostics, value, original])

  useEffect(() => {
    const v = view.current
    if (!v || !focusLine) return
    const line = v.state.doc.line(Math.max(1, Math.min(v.state.doc.lines, focusLine.line)))
    v.dispatch({
      // Behind a key that has its value below, or none yet.
      selection: { anchor: line.text.endsWith(':') ? line.to : line.from },
      effects: EditorView.scrollIntoView(line.from, { y: 'center' }),
    })
    v.focus()
  }, [focusLine])

  useEffect(() => {
    if (searches > 0 && view.current) openSearchPanel(view.current)
  }, [searches])

  return <div ref={host} className={cn('h-full min-h-0 overflow-hidden', className)} />
}
