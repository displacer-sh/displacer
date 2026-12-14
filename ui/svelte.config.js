import { vitePreprocess } from "@sveltejs/vite-plugin-svelte";

export default {
  preprocess: vitePreprocess(),
  compilerOptions: {
    // The app's CSP allows styles from 'self' only, so they go to the built
    // CSS file and never to a <style> the page injects.
    css: "external",
  },
};
