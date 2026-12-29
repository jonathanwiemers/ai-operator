import { defineConfig, type Plugin } from 'vite'
import vue from '@vitejs/plugin-vue'
import ui from '@nuxt/ui/vite'

// The Go binary embeds dist/app (see embed.go). During development, `npm run
// dev` proxies the API and the login to a UI started with `make run-ui`.
const backend = process.env.UI_BACKEND ?? 'http://127.0.0.1:9080'

// Chart.js' scales read a property while their class is created
// (`Ticks.formatters.numeric`, `TimeScale.defaults`). A read may have side
// effects, so the bundler keeps the scales src/ui/charts/register.ts does not
// register. Marking these reads pure drops them and changes nothing else
// (docs/contributing/web-ui.md, "Bundle budget").
const shakeChartScales: Plugin = {
  name: 'shake-chart-scales',
  apply: 'build',
  transform: {
    filter: { id: /chart\.js\/dist\/chart\.js$/ },
    handler: (code) => ({
      code: code.replace(/(callback: |static defaults = )((?:Ticks\.formatters|TimeScale)\.\w+)/g, '$1/*@__PURE__*/ (() => $2)()'),
      map: null,
    }),
  },
}

export default defineConfig({
  plugins: [
    vue(),
    shakeChartScales,
    // Nuxt UI without the Nuxt framework (docs/contributing/web-ui.md, "UI kit").
    ui({
      // Explicit imports only: `npm run build` runs vue-tsc before Vite, so
      // the .d.ts files the auto-imports would generate do not exist yet.
      autoImport: false,
      components: false,
      // colorScheme.ts sets .dark; the theme's colours are static in
      // style.css. Fonts stay system fonts (the Vite plugin's fonts option is
      // off by default and not configurable).
      colorMode: false,
      // Theme classes only for the components the app uses.
      experimental: { componentDetection: true },
      // Icons are bundled from @iconify-json/lucide, so the Iconify API is
      // never asked (connect-src 'self'). `scan` finds literal names such as
      // icon="i-lucide-house" in src; names built at runtime go in `icons`.
      icon: {
        clientBundle: {
          scan: { globInclude: ['src/**/*.{vue,ts}'] },
          icons: [],
        },
      },
    }),
  ],
  build: {
    outDir: 'dist/app',
    emptyOutDir: true,
    assetsInlineLimit: 0,
    // dist/app/.vite/manifest.json: the chunk graph npm run budget follows
    // for each route's chunk (docs/contributing/web-ui.md, "Bundle budget").
    manifest: true,
    rollupOptions: { output: { hashCharacters: 'hex' } },
  },
  server: {
    proxy: {
      '/api': { target: backend, changeOrigin: false },
      '/oauth2': { target: backend, changeOrigin: false },
    },
  },
})
