import { defineConfig } from 'astro/config';

// Fully static build served by the Go binary (or nginx) from web/dist.
// /login/ etc. are emitted as directories; the Go server redirects /login -> /login/.
export default defineConfig({
  output: 'static',
  build: { format: 'directory' },
});
