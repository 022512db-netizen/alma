// Allow `.md` file imports; esbuild bundles them as raw text strings via
// the `loader: { '.md': 'text' }` config in scripts/build-computer-use-mcp.ts.
declare module '*.md' {
    const contents: string;
    export default contents;
}
