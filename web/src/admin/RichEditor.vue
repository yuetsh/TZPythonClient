<template>
  <div class="rte">
    <div class="rte-toolbar" v-if="editor">
      <button type="button" title="撤销" @mousedown.prevent @click="cmd('undo')">撤销</button>
      <button type="button" title="重做" @mousedown.prevent @click="cmd('redo')">重做</button>
      <span class="rte-sep"></span>
      <n-select
        size="tiny"
        :value="currentFontSize()"
        :options="fontSizeOptions"
        :consistent-menu-width="false"
        style="width: 92px"
        title="文字大小"
        @update:value="setFontSize"
      />
      <button type="button" title="标题" :class="{ active: active('heading', { level: 3 }) }" @mousedown.prevent @click="cmd('h3')">标题</button>
      <button type="button" title="正文" :class="{ active: active('paragraph') }" @mousedown.prevent @click="cmd('p')">正文</button>
      <span class="rte-sep"></span>
      <button type="button" title="加粗" :class="{ active: active('bold') }" @mousedown.prevent @click="cmd('bold')"><b>B</b></button>
      <button type="button" title="斜体" :class="{ active: active('italic') }" @mousedown.prevent @click="cmd('italic')"><i>I</i></button>
      <button type="button" title="下划线" :class="{ active: active('underline') }" @mousedown.prevent @click="cmd('underline')"><u>U</u></button>
      <span class="rte-sep"></span>
      <button type="button" title="无序列表" :class="{ active: active('bulletList') }" @mousedown.prevent @click="cmd('ul')">• 列表</button>
      <button type="button" title="有序列表" :class="{ active: active('orderedList') }" @mousedown.prevent @click="cmd('ol')">1. 列表</button>
      <span class="rte-sep"></span>
      <button type="button" title="插入图片" @mousedown.prevent @click="cmd('image')">插入图片</button>
      <button type="button" title="清除格式" @mousedown.prevent @click="cmd('clear')">清除格式</button>
      <input ref="fileInput" type="file" accept="image/png,image/jpeg,image/gif,image/webp" style="display: none" @change="onFile" />
    </div>
    <EditorContent :editor="editor" class="rte-body" />
  </div>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useEditor, EditorContent } from '@tiptap/vue-3'
import StarterKit from '@tiptap/starter-kit'
import Image from '@tiptap/extension-image'
import Placeholder from '@tiptap/extension-placeholder'
import { TextStyle, FontSize } from '@tiptap/extension-text-style'
import { adminApi } from '../shared/api'
import { useFeedback } from '../shared/feedback'

const fb = useFeedback()

const props = defineProps<{ modelValue: string; placeholder?: string }>()
const emit = defineEmits<{ (e: 'update:modelValue', v: string): void }>()

const fileInput = ref<HTMLInputElement | null>(null)
const tick = ref(0)

const editor = useEditor({
  content: props.modelValue || '',
  extensions: [
    StarterKit.configure({
      heading: { levels: [1, 2, 3, 4] },
      link: false,
    }),
    Image.configure({ inline: false, allowBase64: false }),
    TextStyle,
    FontSize,
    Placeholder.configure({
      placeholder: () => props.placeholder || '请输入题干内容，可插入图片…',
    }),
  ],
  onUpdate: ({ editor }) => {
    emit('update:modelValue', editor.isEmpty ? '' : editor.getHTML())
  },
  onTransaction: () => {
    tick.value++
  },
})

function active(name: string, attrs?: Record<string, any>) {
  void tick.value
  return !!editor.value?.isActive(name, attrs)
}

const fontSizeOptions = [
  { label: '默认', value: '' },
  { label: '12px', value: '12px' },
  { label: '14px', value: '14px' },
  { label: '16px', value: '16px' },
  { label: '18px', value: '18px' },
  { label: '20px', value: '20px' },
  { label: '24px', value: '24px' },
  { label: '28px', value: '28px' },
  { label: '32px', value: '32px' },
  { label: '36px', value: '36px' },
  { label: '48px', value: '48px' },
]

function currentFontSize() {
  void tick.value
  return editor.value?.getAttributes('textStyle').fontSize || ''
}

function setFontSize(v: string) {
  const e = editor.value
  if (!e) return
  if (!v) e.chain().focus().unsetFontSize().run()
  else e.chain().focus().setFontSize(v).run()
}

function cmd(name: string) {
  const e = editor.value
  if (!e) return
  switch (name) {
    case 'bold':
      e.chain().focus().toggleBold().run()
      break
    case 'italic':
      e.chain().focus().toggleItalic().run()
      break
    case 'underline':
      e.chain().focus().toggleUnderline().run()
      break
    case 'h3':
      e.chain().focus().toggleHeading({ level: 3 }).run()
      break
    case 'p':
      e.chain().focus().setParagraph().run()
      break
    case 'ul':
      e.chain().focus().toggleBulletList().run()
      break
    case 'ol':
      e.chain().focus().toggleOrderedList().run()
      break
    case 'clear':
      e.chain().focus().unsetAllMarks().clearNodes().run()
      break
    case 'image':
      fileInput.value?.click()
      break
    case 'undo':
      e.chain().focus().undo().run()
      break
    case 'redo':
      e.chain().focus().redo().run()
      break
  }
}

async function onFile(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files && input.files[0]
  input.value = ''
  if (!file) return
  if (file.size > 5 * 1024 * 1024) {
    fb.warn('图片不能超过 5 MB')
    return
  }
  try {
    const fd = new FormData()
    fd.append('file', file)
    const res = await adminApi<{ url: string }>('POST', '/api/admin/uploads', fd)
    const ed = editor.value
    if (!ed) return
    ed.chain().focus().setImage({ src: res.url }).run()
  } catch (err: any) {
    fb.error('图片上传失败：' + (err.message || '未知错误'))
  }
}

watch(
  () => props.modelValue,
  (v) => {
    const ed = editor.value
    if (!ed) return
    const incoming = v || ''
    if (incoming === ed.getHTML()) return
    if (!incoming && ed.isEmpty) return
    ed.commands.setContent(incoming, { emitUpdate: false })
  },
)
</script>
