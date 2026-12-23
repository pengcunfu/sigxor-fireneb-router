<script setup>
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { basicSetup, EditorView } from 'codemirror'
import { Compartment, EditorState } from '@codemirror/state'
import { keymap } from '@codemirror/view'
import { indentWithTab } from '@codemirror/commands'
import { StreamLanguage } from '@codemirror/language'
import { json } from '@codemirror/lang-json'
import { toml } from '@codemirror/legacy-modes/mode/toml'
import { yaml } from '@codemirror/legacy-modes/mode/yaml'

const props = defineProps({
  modelValue: { type: String, default: '' },
  language: { type: String, default: '' },
})

const emit = defineEmits(['update:modelValue', 'save'])

const host = ref(null)
let view = null
const langCompartment = new Compartment()

// 与面板整体风格对齐的浅色主题。
const editorTheme = EditorView.theme(
  {
    '&': {
      height: '100%',
      fontSize: '12.5px',
      backgroundColor: 'var(--fn-surface)',
      color: 'var(--fn-text)',
    },
    '&.cm-focused': { outline: 'none' },
    '.cm-scroller': {
      fontFamily: 'ui-monospace, "Cascadia Code", Consolas, monospace',
      lineHeight: '1.55',
      overflow: 'auto',
    },
    '.cm-content': { padding: '10px 0', caretColor: 'var(--fn-text)' },
    '.cm-line': { padding: '0 12px' },
    '.cm-gutters': {
      backgroundColor: 'var(--fn-surface-2)',
      color: 'var(--fn-muted)',
      borderRight: '1px solid var(--fn-border)',
    },
    '.cm-activeLineGutter': { backgroundColor: 'transparent' },
    '.cm-activeLine': { backgroundColor: 'color-mix(in srgb, var(--fn-s1) 4%, transparent)' },
    '.cm-selectionBackground, &.cm-focused .cm-selectionBackground, ::selection': {
      backgroundColor: 'color-mix(in srgb, var(--fn-s1) 20%, transparent)',
    },
    '.cm-cursor': { borderLeftColor: 'var(--fn-text)' },
    '&.cm-focused .cm-matchingBracket': {
      backgroundColor: 'color-mix(in srgb, var(--fn-s1) 14%, transparent)',
      outline: '1px solid color-mix(in srgb, var(--fn-s1) 40%, transparent)',
    },
  },
  { dark: false },
)

function languageExtension(lang) {
  if (lang === 'json') return json()
  if (lang === 'toml') return StreamLanguage.define(toml)
  if (lang === 'yaml') return StreamLanguage.define(yaml)
  return []
}

const extraKeymap = keymap.of([
  {
    key: 'Mod-s',
    preventDefault: true,
    run: () => {
      emit('save')
      return true
    },
  },
  indentWithTab,
])

onMounted(() => {
  view = new EditorView({
    parent: host.value,
    state: EditorState.create({
      doc: props.modelValue || '',
      extensions: [
        basicSetup,
        editorTheme,
        extraKeymap,
        langCompartment.of(languageExtension(props.language)),
        EditorView.updateListener.of((update) => {
          if (update.docChanged) emit('update:modelValue', update.state.doc.toString())
        }),
      ],
    }),
  })
})

// 外部改动（重新加载、格式化、切换文件）同步进编辑器。
watch(
  () => props.modelValue,
  (value) => {
    if (!view) return
    const cur = view.state.doc.toString()
    const next = value || ''
    if (next === cur) return
    view.dispatch({ changes: { from: 0, to: cur.length, insert: next } })
  },
)

watch(
  () => props.language,
  (lang) => {
    if (!view) return
    view.dispatch({ effects: langCompartment.reconfigure(languageExtension(lang)) })
  },
)

onBeforeUnmount(() => {
  if (view) view.destroy()
  view = null
})
</script>

<template>
  <div ref="host" class="code-editor" />
</template>

<style scoped>
.code-editor {
  flex: 1;
  min-height: 0;
  min-width: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  border: 1px solid var(--fn-border);
  border-radius: 8px;
  background: var(--fn-surface);
}

.code-editor:focus-within {
  border-color: var(--fn-s1);
  box-shadow: 0 0 0 2px color-mix(in srgb, var(--fn-s1) 18%, transparent);
}

.code-editor :deep(.cm-editor) {
  flex: 1;
  min-height: 0;
}
</style>
