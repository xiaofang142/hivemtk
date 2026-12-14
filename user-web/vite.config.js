import { print as _print } from './scripts/lib/stdout.cjs';
import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import Components from 'unplugin-vue-components/vite'
import { ElementPlusResolver } from 'unplugin-vue-components/resolvers'
import { VitePWA } from 'vite-plugin-pwa'
import * as ElementPlusIconsVue from '@element-plus/icons-vue'
import { resolve, basename } from 'path'
import { writeFileSync, mkdirSync } from 'fs'
import { fileURLToPath } from 'node:url'
import { execFileSync } from 'node:child_process'
import { generateJSON } from '@intlify/bundle-utils'

const configDirectory = fileURLToPath(new URL('.', import.meta.url))

// ============================================================================
// PWA 彻底防旧页/404 方案
// ----------------------------------------------------------------------------
// 根因链：
//   旧 SW 拦截 HTML 导航 → 返回旧 precache 的 index.html
//   → 旧 index.html 引用旧 hash chunk → rsync 删旧 chunk → 404
//   → 用户看到白屏/功能不全
//
// 四层防御：
//   Layer 1: 不让 SW 拦截 HTML 导航（navigateFallback + NavigationRoute 全部移除）
//            index.html 永远走网络（HTTP Cache-Control: no-cache）
//            静态资源 (JS/CSS/图片) 继续 precache — hash 命名天然无冲突
//   Layer 2: skipWaiting + clientsClaim — 新 SW 构建后立即 activate, 不等 tab 关
//   Layer 3: buildId 写入 version.json — 每次构建生成新 buildId, 写入
//            dist/version.json 和 sw.js 头部, 可用于版本探测
//   Layer 4: rsync 不删 assets/ — 保留旧 chunk, 即使极端情况也不会 404
// ============================================================================

// 每次构建生成唯一 buildId (git commit hash + 时间戳)
function generateBuildId() {
  try {
    const gitHash = execFileSync('git', ['rev-parse', '--short', 'HEAD'], { cwd: configDirectory, encoding: 'utf-8' }).trim()
    return `${gitHash}-${Date.now()}`
  } catch {
    return `build-${Date.now()}`
  }
}
const BUILD_ID = generateBuildId()

// 自定义插件: 构建时生成 dist/version.json
// main.js 启动时 fetch 这个文件对比 localStorage 里的版本
// 发现 buildId 变化 → unregister SW → 清 cache → reload
const versionJsonPlugin = {
  name: 'generate-version-json',
  apply: 'build',
  closeBundle() {
    try {
      mkdirSync('dist', { recursive: true })
    } catch { /* 忽略异常：失败时保持既有状态，不打断用户 */ }
    writeFileSync(
      'dist/version.json',
      JSON.stringify({
        buildId: BUILD_ID,
        buildTime: new Date().toISOString(),
        url: './index.html',
      }, null, 2),
      'utf-8'
    )
    _print(`\n[version.json] buildId = ${BUILD_ID}\n`)
  },
}

// =============================================================
// 单一源约束（user-web / user-server 端口对齐）
// 单一代码源：user-server/internal/config/ports.go
// 单一文档源：user-server/docs/dev/DEVELOPMENT.md §2.4 端口对照表
// 跨包对齐：
//   - user-server DefaultListenPort="8204"（本文件 proxy target）
//   - user-web 自身 dev port=8211（本文件 server.port）
//   - bridge 端 src/core/constants.js DEFAULT_USER_SERVER.port=8204
// 严禁"软启动"——所有端口字面量必须与 ports.go / DEVELOPMENT.md §2.4 严格一致。
// =============================================================

// Element Plus 图标按需自动导入 resolver
//
// 背景：ElementPlusResolver 默认仅匹配 `El*` 前缀组件与 `ElIcon*` 前缀图标,
// 不处理模板里裸用的 `<Edit />`、`<CircleCloseFilled />` 等图标组件名。
// 此处构造一个自定义 resolver,在编译期把模板里裸用的图标名解析为
// `import { IconName } from '@element-plus/icons-vue'`,实现"按需导入"。
//
// 与 main.js 中删除的全量 `app.component(key, component)` 注册循环等价,
// 但仅注入实际被模板引用的图标,显著减小首屏 bundle 体积。
//
const epIconNames = new Set(Object.keys(ElementPlusIconsVue))
function ElementPlusIconResolver(name) {
  // 仅当 name 是 @element-plus/icons-vue 导出的图标名时才解析
  // 跳过 El 前缀(由 ElementPlusResolver 处理)、跳过小写开头(自定义组件)
  if (!/^[A-Z][a-zA-Z0-9]+$/.test(name)) return
  if (!epIconNames.has(name)) return
  return {
    name,
    from: '@element-plus/icons-vue',
  }
}

// https://vite.dev/config/
export default defineConfig({
  plugins: [
    // 自定义: 构建时生成 dist/version.json (main.js 用来探测版本)
    versionJsonPlugin,
    // 自定义: 把 ./src/i18n/locales/*.json 预编译为消息函数再交给应用。
    // 背景: @intlify/unplugin-vue-i18n v11 对资源统一走 JIT（输出消息 AST），
    // 而它同时把 vue-i18n 别名到运行时构建（runtimeOnly 默认 true，无消息编译器），
    // 运行时构建解析 AST 会抛 UNEXPECTED_RETURN_TYPE，导致所有 t() 全挂、白屏。
    // 此处用同版本的 generateJSON 以 jit:false 产出函数形式消息，与运行时构建配对，
    // 无 new Function，CSP script-src 'self' 安全；exclude 让 intlify 跳过这些文件。
    {
      name: 'hivemtk-i18n-functions',
      // post: 在 vite:json 之后运行。vite:json 会把 .json 先转成模块，
      // 这里忽略它的输出、直接读盘重做函数预编译，避免被二次加工。
      enforce: 'post',
      async transform(source, id) {
        const cleanId = id.split('?')[0]
        if (!cleanId.endsWith('.json') || !cleanId.includes('/src/i18n/locales/')) return null
        try {
          const { readFileSync } = await import('fs')
          const raw = readFileSync(cleanId, 'utf-8')
          const locale = basename(cleanId, '.json')
          const { code } = generateJSON(raw, {
            type: 'bare',
            locale,
            jit: false,
            strictMessage: false,
            escapeHtml: false,
            forceStringify: false,
            env: process.env.NODE_ENV === 'production' ? 'production' : 'development',
          })
          return { code: `export default ${code}`, map: null }
        } catch (e) {
          console.error(`[hivemtk-i18n-functions] 预编译失败 ${cleanId}:`, e.message)
          return null
        }
      },
    },
    // 预编译 i18n 资源（./src/i18n/locales/*.json），运行期不再编译消息，
    // 避免 vue-i18n 用 new Function 触发 CSP script-src 'self' 的 unsafe-eval 拦截。
    // runtimeOnly 默认 true：改用 vue-i18n 运行时构建（无消息编译器）。
    // strictMessage:false 因为部分翻译含 <g>/<x>/<string> 等占位标签，按字面量保留。
    // 注：@intlify/unplugin-vue-i18n 已移除——它的 include/exclude 配了同一路径等于
    // 空转（locales 预编译由上面的 hivemtk-i18n-functions 独立完成），却拖进
    // fast-glob→micromatch→braces 传递链（GHSA-vfj7-8cjw-p6xm 无补丁版本，
    // npm audit high 恒红）。locales 的 exclude 注释保留给 vue() 插件段参考。
    vue({
      compilerOptions: {
        // 禁用深度选择器弃用警告
        isCustomElement: () => false,
        whitespace: 'condense',
        // 添加自定义编译器选项以禁用警告
        compatConfig: {
          MODE: 3
        }
      }
    }),
    // Element Plus 按需自动导入：
    //   - 图标(裸用 <Edit /> 等): 由 ElementPlusIconResolver 解析,从 @element-plus/icons-vue 注入 import
    //   - 组件(<ElXxx />): 由 ElementPlusResolver 解析(此处仍保留 app.use(ElementPlus) 全量注册,
    //     两者并存不冲突,组件自动导入仅作降级路径)
    //   - importStyle:false: 不自动注入组件 CSS(仍走 main.js 中的 'element-plus/dist/index.css' 全量样式,
    // 待 后续阶段再切换为按需 CSS
    // 参考: https://element-plus.org/en-US/guide/quickstart.html#on-demand-import
    Components({
      resolvers: [
        ElementPlusIconResolver,
        ElementPlusResolver({
          importStyle: false,
        }),
      ],
      dts: 'src/types/components.d.ts',
    }),
    // ==========================================================================
    // PWA v2 — 彻底解决旧页面/404 问题
    // --------------------------------------------------------------------------
    // 关键改动:
    //   1. 移除 navigateFallback / NavigationRoute — HTML 导航不走 SW, 永远走网络
    //      (index.html 已 Cache-Control: no-cache, 每次都拿到最新版)
    //   2. 移除 additionalManifestEntries 里的 HTML 路由 — 不 precache 任何 HTML
    //      静态资源 (JS/CSS/图片) 继续 precache — hash 命名天然无冲突
    //   3. skipWaiting + clientsClaim — 新 SW 立即 activate, 不等用户关 tab
    //   4. injectRegister: false — main.js 自己写 SW 注册 + 版本检测逻辑
    //   5. manifest 用动态 buildId 做 revision — 每次构建触发 SW 更新
    //
    // 这样: 旧 SW 不会拦截导航 → 不会返回旧 index.html → 不会引用被删的旧 chunk → 不会 404
    // ==========================================================================
    VitePWA({
      registerType: 'prompt',            // main.js 手动注册 SW
      injectRegister: false,             // 关闭自动注入 sw-register.js
      manifest: {
        name: 'AI营销套件',
        short_name: 'HiveMtk',
        description: 'HiveMtk 企业级 AI 智能体客服平台',
        start_url: '/',
        display: 'standalone',
        background_color: '#ffffff',
        theme_color: '#409EFF',
        // 加 buildId 让 manifest 每次构建都变, 触发 SW 重新 precache
        buildId: BUILD_ID,
        icons: [
          { src: '/favicon.svg', sizes: 'any', type: 'image/svg+xml' },
        ],
      },
      devOptions: { enabled: false },
      workbox: {
        // ---- 关键: 不 precache 任何 HTML, 不让 SW 拦截导航 ----
        // navigateFallback: null — 显式禁用 NavigationRoute
        // workbox 默认会生成 navigateFallback:'/index.html' 的 NavigationRoute,
        // 必须显式 null 才能干掉它。否则旧 SW 仍会拦截导航 → 返回旧 index.html → 404。
        navigateFallback: null,
        // 静态资源继续 precache (hash 命名, 新旧共存不冲突)
        globPatterns: ['**/*.{js,css,svg,png,woff2,webp}'],
        // 排除 HTML 和 manifest, 这俩走网络
        globIgnores: ['**/*.html', 'manifest.webmanifest', 'version.json'],
        // 单文件 precache 上限：2MiB → 4MiB。
        //
        // 为什么必须调：9 个语言包被 i18n/index.js **静态**导入，会打成一个
        // 2.004MiB 的 chunk（assets/i18n-*.js），正好顶破 workbox 默认的 2MiB
        // 上限 ⇒ error during build，**生产构建直接挂掉**（38f9fce2 加的页面
        // 导览文案让语言包涨了近一倍，从 1.16MiB 涨到 2.00MiB）。
        //
        // 为什么是「调上限」而不是「把语言包排除出 precache」：本仓的 SW 是
        // **版本管理**用的（main.js 靠它做 buildId 比对 + 换版时清缓存），
        // 而且 registerType 是 'prompt'、main.js 只在「已有 controller」时才
        // 发 SKIP_WAITING —— 实测这个 SW 装上后**从不接管页面**
        // （navigator.serviceWorker.controller 恒为 false），
        // 于是 runtimeCaching 那套根本不会触发。语言包一旦被排除出 precache，
        // 离线可用性就只剩浏览器 HTTP 缓存兜底 —— 比改之前的既成事实更差。
        // 所以保留 precache（离线能力不变），只把上限抬到容得下。
        maximumFileSizeToCacheInBytes: 4 * 1024 * 1024,
        // skipWaiting + clientsClaim: 新 SW 构建后立即 activate
        // 不等所有 tab 关闭, 也不用等用户下次导航
        skipWaiting: true,
        clientsClaim: true,
        // 每次构建动态变更 precache manifest (buildId 作为缓存键)
        // 让 workbox 正确区分新旧版本
        //
        // ⚠️ version.json 绝不进 precache（2026-11-13 O 轮实证修）：
        // workbox 的 precache 路由按 **URL** 匹配，与请求的 cache mode 无关——
        // main.js 里 fetch('/version.json', { cache: 'no-store' }) 照样被旧 SW 的
        // precache 命中，拿到的是**旧 version.json** ⇒ localBuildId===remoteBuildId
        // ⇒ 版本自检永远判"一致" ⇒ 不 unregister、不 reload，用户被钉死在旧版。
        // 实测：线上 d5ce0d15(11-10) 的 SW 让 ego 浏览器停留 4 天旧版，手动
        // unregister+清 caches 才加载到 11-13 新版（index-BHp1VXUp.js）。
        // 移除后自检请求必走网络；离线时 fetch 失败仅 console.warn 后 return，
        // 不影响任何功能（globIgnores 已同步排除 version.json）。
        cleanupOutdatedCaches: true,
        runtimeCaching: [
          // i18n 语言包 chunk: StaleWhileRevalidate（先用缓存秒开，后台更新）
          //
          // 语言包**仍然在 precache 里**（见上：离线能力不能退化），这条规则是
          // 叠加的第二道缓存：命中后走 SW 缓存、后台顺手更新一份。
          // 注意要匹配**构建产物路径**（/assets/i18n-*.js），不是源文件路径。
          {
            urlPattern: ({ url }) => /\/assets\/i18n-[^/]+\.js$/.test(url.pathname),
            handler: 'StaleWhileRevalidate',
            options: {
              cacheName: 'i18n-chunk-v1',
              expiration: { maxEntries: 8, maxAgeSeconds: 60 * 60 * 24 * 30 },
            },
          },
          // 图片: StaleWhileRevalidate (先显示缓存, 后台更新)
          {
            urlPattern: ({ request }) => request.destination === 'image',
            handler: 'StaleWhileRevalidate',
            options: {
              cacheName: 'images-v1',
              expiration: { maxEntries: 120, maxAgeSeconds: 60 * 60 * 24 * 30 },
            },
          },
          // （2026-11-13 O 轮二次审核移除）/api/static/ CacheFirst 死规则：
          // user-server 全仓 0 条 /api/static 路由、nginx 也无该前缀匹配，
          // 这条运行时缓存永远不会命中，白占一条规则。
          // 字体文件: CacheFirst
          {
            urlPattern: ({ request }) =>
              request.destination === 'font' ||
              /\.(woff2?|ttf|eot|otf)$/.test(request.url),
            handler: 'CacheFirst',
            options: {
              cacheName: 'fonts-v1',
              expiration: { maxEntries: 32, maxAgeSeconds: 60 * 60 * 24 * 90 },
            },
          },
        ],
      },
    }),
  ],
  resolve: {
    // vue 必须去重：@vue-flow 等依赖被 Vite 预构建时若解析到第二份 Vue 运行时，
    // 模块级 currentRenderingInstance 不共享，renderSlot 读 null 报 "reading 'ce'"
    dedupe: ['vue'],
    alias: {
      '@': resolve(configDirectory, 'src'),
    },
  },
  css: {
    preprocessorOptions: {
      scss: {
        // 全局自动注入变量 —— 所有 <style lang="scss"> 块可直接用 $primary-color 等
        // 使用 @ 别名路径，确保无论文件在哪都能正确解析
        additionalData: '@use "@/styles/variables.scss" as *;',
      }
    },
    // 添加CSS配置以处理深度选择器警告
    devSourcemap: true
  },
  // 添加构建选项以禁用警告
  build: {
    outDir: 'dist',
    sourcemap: false,
    chunkSizeWarningLimit: 1600,
    rollupOptions: {
      output: {
        // Vite 8 使用 Rolldown 打包，manualChunks 必须为函数形式（对象形式报 "Expected Function"）。
        // 分桶语义与原对象式保持一致：vue / elementPlus / echarts / utils。
        manualChunks(id) {
          const locale = id.replace(/\\/g, '/').match(/\/src\/i18n\/locales\/(ar|de|en|es|fr|ja|pt|ru|zh)\.json$/)
          if (locale) return `locale-${locale[1]}`
          if (!id.includes('node_modules')) return
          if (id.includes('element-plus') || id.includes('@element-plus')) return 'elementPlus'
          if (id.includes('echarts') || id.includes('zrender')) return 'echarts'
          if (id.includes('axios') || id.includes('dompurify')) return 'utils'
          if (
            id.includes('vue-router') ||
            id.includes('pinia') ||
            /\/node_modules\/(@vue|vue)\//.test(id)
          )
            return 'vue'
        }
      }
    }
  },
  // 添加服务器配置以禁用警告
  server: {
    port: 8211,
    strictPort: false, // 端口被占用时自动递增
    host: true, // 允许外部访问
    allowedHosts: true, // 允许 frp 反代的外部域名访问
    open: false, // 不自动打开浏览器
    hmr: {
      overlay: false
    },
    proxy: {
      '/api': {
        // 本地冒烟可用 USER_SERVER_PORT 覆盖后端端口（默认 8204）
        target: `http://localhost:${process.env.USER_SERVER_PORT || 8204}`,
        changeOrigin: true,
        secure: false,
        ws: true
      },
      '/files': {
        target: `http://localhost:${process.env.USER_SERVER_PORT || 8204}`,
        changeOrigin: true,
        secure: false
      }
    }
  },
  // 添加优化选项
  optimizeDeps: {
    // dompurify / echarts 等是被懒加载（动态 import）或较大体积的依赖，
    // 若不在启动期预打包，首次被页面请求时 Vite 会临时优化，期间对该依赖的请求返回
    // 504，导致 import 该依赖的页面（sms/Jobs、chatChannel/List、email/Drafts、
    // whatsappBot/BulkMessaging 等）白屏。显式 include 使其在 server 启动期完成预构建。
    include: ['vue', 'vue-router', 'pinia', 'element-plus', 'axios', 'dompurify', 'echarts']
  },
  // 添加自定义配置以禁用警告
  define: {
    __VUE_OPTIONS_API__: true,
    __VUE_PROD_DEVTOOLS__: false,
    // 桥接扩展「线上」地址不在这里注入：实测 vite 的 define 对
    // src/views ← ../../bridge/src 这条跨目录 import 的模块不生效（探针
    // 字面量也进不了产物）。页面改用 Vite 原生 import.meta.env
    // （VITE_BRIDGE_ONLINE_SERVER），由 deploy.sh 构建时传入。
    'process.env': {}
  }
})
