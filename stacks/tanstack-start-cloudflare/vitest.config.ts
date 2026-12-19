// Unit tests only. Vitest would otherwise load vite.config.ts, whose Cloudflare
// plugin crashes it ("depsOptimizer is required in dev mode"). For tests that
// need the Workers runtime, use @cloudflare/vitest-pool-workers.
import { defineConfig } from "vitest/config";

export default defineConfig({
	resolve: { tsconfigPaths: true },
});
