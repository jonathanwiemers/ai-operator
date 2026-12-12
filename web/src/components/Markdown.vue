<script setup lang="ts">
import { h } from 'vue'
import { renderInline, renderMarkdown, type UploadRewrite } from '../markdown'
import ExtLink from './ExtLink.vue'

// Agent and human text rendered by markdown.ts: no HTML string, links only
// to http(s) URLs. block renders paragraphs, lists, code and tables; inline
// renders one line for rows that are links already (links show as their
// label). variant picks the block spacing: note for chat, events and prompts,
// doc for research results and retrospectives. headingLevel: the level of a
// "#" heading (research reports); without it headings are bold paragraphs.
// uploads (plan drafts): upload links of the plan's project point at the
// Desk route, a relative link that opens in a new tab.
const props = withDefaults(
  defineProps<{ text: string; mode?: 'block' | 'inline'; variant?: 'note' | 'doc'; headingLevel?: number; uploads?: UploadRewrite }>(),
  { mode: 'block', variant: 'note' },
)

const Rendered = () =>
  props.mode === 'inline'
    ? renderInline(props.text)
    : renderMarkdown(
        props.text,
        (href, label) =>
          href.startsWith('/') ? h('a', { href, target: '_blank', rel: 'noopener' }, label) : h(ExtLink, { href, nofollow: true }, () => label),
        props.headingLevel,
        Date.now(),
        props.uploads,
      )
</script>

<template>
  <span v-if="mode === 'inline'" class="md-inline"><Rendered /></span>
  <div v-else class="md" :class="variant === 'doc' ? 'md-doc' : 'md-note'"><Rendered /></div>
</template>

<style scoped>
/* Sizes and corners are in style.css, next to the other .md rules. */

/* Refs, URLs and code tokens break anywhere rather than widen their row. */
.md,
.md-inline {
  overflow-wrap: anywhere;
}

/* note */
.md-note :deep(p) {
  margin: 0 0 6px;
}
.md-note :deep(p:last-child) {
  margin-bottom: 0;
}
.md-note :deep(ul),
.md-note :deep(ol) {
  margin: 6px 0;
  padding-left: 1.2em;
}

/* doc */
.md-doc {
  line-height: 1.6;
}

.md-doc :deep(p),
.md-doc :deep(ul),
.md-doc :deep(ol),
.md-doc :deep(pre),
.md-doc :deep(blockquote) {
  margin: 0 0 10px;
}

.md-doc > :deep(:last-child) {
  margin-bottom: 0;
}

.md-doc :deep(li > p) {
  margin: 0;
}

.md-doc :deep(ul),
.md-doc :deep(ol) {
  padding-left: 22px;
}

.md-doc :deep(blockquote) {
  padding-left: 12px;
  border-left: 3px solid var(--border-strong);
  color: var(--text-2);
}

.md-doc :deep(.ext) {
  display: inline;
}
</style>
