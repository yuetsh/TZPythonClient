import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
  plugins: [
    vue(),
    {
      name: 'admin-history-fallback',
      configureServer(server) {
        server.middlewares.use((req, _res, next) => {
          const path = (req.url || '').split('?')[0]
          if (path === '/admin' || (path.startsWith('/admin/') && !path.endsWith('.html'))) {
            req.url = '/admin.html'
          }
          next()
        })
      },
    },
  ],
  build: {
    target: 'chrome91',
    cssTarget: 'chrome91',
    outDir: 'dist',
    emptyOutDir: true,
    rollupOptions: {
      input: {
        student: 'student.html',
        admin: 'admin.html',
      },
    },
  },
  server: {
    port: 5173,
    proxy: {
      '/api': 'http://127.0.0.1:8080',
      '/files': 'http://127.0.0.1:8080',
    },
  },
})
