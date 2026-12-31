import { defineConfig } from "mygo-cli";

export default defineConfig({
  name: "Hopper",
  identifier: "dev.hopper.studio",
  version: "0.1.1",
  devUrl: "http://localhost:5173",
  devCommand: "bun run dev:web",
  buildCommand: "bun run build:web",
  frontendDist: "dist",
  bindings: "src/mygo.ts",
  out: "build",
});
