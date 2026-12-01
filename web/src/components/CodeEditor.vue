<script setup lang="ts">
import { ref, watch, onMounted, onBeforeUnmount, nextTick } from 'vue'
import { EditorState, Compartment, type Extension } from '@codemirror/state'
import { EditorView, keymap, type ViewUpdate } from '@codemirror/view'
import { basicSetup } from 'codemirror'
import { oneDark } from '@codemirror/theme-one-dark'
import { LanguageDescription } from '@codemirror/language'
import { languages } from '@codemirror/language-data'
import { json } from '@codemirror/lang-json'
import { xml } from '@codemirror/lang-xml'
import { search } from '@codemirror/search'
import { createFindPanel } from './find-panel'
import type { Jump } from '../search'

const props = withDefaults(
  defineProps<{ modelValue: string; path: string; dark: boolean; readonly?: boolean; jump?: Jump | null }>(),
  { readonly: false, jump: null },
)
const emit = defineEmits<{
  (e: 'update:modelValue', value: string): void
  (e: 'save'): void
  (e: 'jumped', seq: number): void
}>()

const host = ref<HTMLDivElement | null>(null)
let view: EditorView | null = null

// Compartments let language, theme and read-only state change without rebuilding the editor.
const langConf = new Compartment()
const themeConf = new Compartment()
const roConf = new Compartment()

function themeExt(dark: boolean): Extension {
  return dark ? oneDark : []
}

// Explicit mappings are static imports, so they never depend on an async lookup.
const STATIC: [RegExp, () => Extension][] = [
  [/\.(json|jsonc|map)$/i, () => json()],
  [/\.(xml|plist|svg|xsd|xsl|xib|storyboard|rss|wsdl)$/i, () => xml()],
]

// The bundled language set has no Makefile grammar; the shell grammar is the closest fit.
const MAKE_NAME = /^(gnumakefile|makefile)$/i
const MAKE_EXT = /\.mk$/i

async function languageExt(path: string): Promise<Extension> {
  const name = path.slice(path.lastIndexOf('/') + 1)
  for (const [re, make] of STATIC) if (re.test(name)) return make()

  const desc =
    MAKE_NAME.test(name) || MAKE_EXT.test(name)
      ? languages.find((l) => l.name === 'Shell') ?? null
      : LanguageDescription.matchFilename(languages, name)
  if (!desc) return []
  try {
    return await desc.load()
  } catch (err) {
    console.warn(`language load failed for ${name}`, err)
    return []
  }
}

// Only the newest request may apply, so a slow earlier load cannot overwrite a later file's language.
let langSeq = 0
function applyLanguage(p: string) {
  const seq = ++langSeq
  void languageExt(p).then((ext) => {
    if (seq === langSeq) view?.dispatch({ effects: langConf.reconfigure(ext) })
  })
}

// Selects the match from a project-search jump. Columns count characters, not UTF-16 units.
function applyJump() {
  const j = props.jump
  if (!j || !view || j.path !== props.path) return
  const doc = view.state.doc
  const line = doc.line(Math.min(Math.max(j.line, 1), doc.lines))
  const start = Array.from(line.text).slice(0, Math.max(0, j.col - 1)).join('').length
  const from = line.from + start
  const to = Math.min(line.to, from + j.len)
  view.dispatch({
    selection: { anchor: from, head: to },
    effects: EditorView.scrollIntoView(from, { y: 'center' }),
  })
  emit('jumped', j.seq)
}

onMounted(() => {
  if (!host.value) return
  view = new EditorView({
    parent: host.value,
    state: EditorState.create({
      doc: props.modelValue,
      extensions: [
        basicSetup,
        search({ top: true, createPanel: createFindPanel }),
        langConf.of([]),
        themeConf.of(themeExt(props.dark)),
        roConf.of(EditorState.readOnly.of(props.readonly)),
        keymap.of([
          {
            key: 'Mod-s',
            run: () => {
              emit('save')
              return true
            },
          },
        ]),
        EditorView.updateListener.of((u: ViewUpdate) => {
          if (u.docChanged) emit('update:modelValue', u.state.doc.toString())
        }),
      ],
    }),
  })
  applyLanguage(props.path)
  // A jump that opened this file is applied once the editor exists.
  void nextTick(applyJump)
})

// External value changes (file reloaded, another version picked) replace the document.
watch(
  () => props.modelValue,
  (v) => {
    if (!view) return
    const cur = view.state.doc.toString()
    if (cur !== v) view.dispatch({ changes: { from: 0, to: cur.length, insert: v } })
  },
)

watch(
  () => props.path,
  (p) => applyLanguage(p),
)

watch(
  () => props.dark,
  (d) => view?.dispatch({ effects: themeConf.reconfigure(themeExt(d)) }),
)

watch(
  () => props.readonly,
  (ro) => view?.dispatch({ effects: roConf.reconfigure(EditorState.readOnly.of(ro)) }),
)

// A new jump in the same file (a different hit was picked) is applied after the DOM settles.
watch(
  () => props.jump?.seq,
  () => void nextTick(applyJump),
)

onBeforeUnmount(() => {
  view?.destroy()
  view = null
})
</script>

<template>
  <div ref="host" class="cm-host" />
</template>
