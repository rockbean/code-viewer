<script setup lang="ts">
import { ref, watch, onMounted, onBeforeUnmount } from 'vue'
import { EditorState, Compartment, type Extension } from '@codemirror/state'
import { EditorView, keymap, type ViewUpdate } from '@codemirror/view'
import { basicSetup } from 'codemirror'
import { oneDark } from '@codemirror/theme-one-dark'
import { LanguageDescription } from '@codemirror/language'
import { languages } from '@codemirror/language-data'
import { json } from '@codemirror/lang-json'
import { xml } from '@codemirror/lang-xml'

const props = withDefaults(
  defineProps<{ modelValue: string; path: string; dark: boolean; readonly?: boolean }>(),
  { readonly: false },
)
const emit = defineEmits<{
  (e: 'update:modelValue', value: string): void
  (e: 'save'): void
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

onMounted(() => {
  if (!host.value) return
  view = new EditorView({
    parent: host.value,
    state: EditorState.create({
      doc: props.modelValue,
      extensions: [
        basicSetup,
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

watch(() => props.path, (p) => applyLanguage(p))

watch(
  () => props.dark,
  (d) => view?.dispatch({ effects: themeConf.reconfigure(themeExt(d)) }),
)

watch(
  () => props.readonly,
  (ro) => view?.dispatch({ effects: roConf.reconfigure(EditorState.readOnly.of(ro)) }),
)

onBeforeUnmount(() => {
  view?.destroy()
  view = null
})
</script>

<template>
  <div ref="host" class="cm-host" />
</template>
