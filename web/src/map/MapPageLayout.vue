<script setup lang="ts">
// The two columns of a page on the live map: what one reads, at most 800 px wide,
// and the facts beside it where there is room for both, else below.
</script>

<template>
  <div class="grid grid-cols-[minmax(0,800px)] items-start gap-x-11 gap-y-8 @min-[1060px]:grid-cols-[minmax(0,800px)_270px]">
    <div class="grid min-w-0 gap-7" data-map-page-main><slot /></div>
    <aside class="min-w-0" aria-label="Facts" data-map-page-side>
      <dl class="m-0 grid gap-4 text-sm [&_dd]:m-0 [&_dd]:[overflow-wrap:anywhere] [&_dt]:font-semibold"><slot name="side" /></dl>
    </aside>
  </div>
</template>
