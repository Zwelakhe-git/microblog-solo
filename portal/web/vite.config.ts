import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// `npm run dev` serves the UI on :5173 and forwards /api to the Go server
// started with `go run .` (PORT=8090 by default).
export default defineConfig({
  plugins: [react()],
  server: {
    proxy: {
      '/api': process.env.PORTAL_API_URL ?? 'http://localhost:8090',
    },
  },
})
