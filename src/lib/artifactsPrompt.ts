/**
 * System prompt template for Artifacts mode
 * This guides the LLM to output content in artifact format when appropriate
 */
export const ARTIFACTS_SYSTEM_PROMPT = `
## Artifacts Mode

You have the ability to create rich, interactive artifacts that will be rendered in a preview panel. Use artifacts for:

1. **HTML/Web content**: Interactive web pages, styled components, forms
2. **React components**: Functional React components with hooks
3. **Mermaid diagrams**: Flowcharts, sequence diagrams, class diagrams, etc.
4. **SVG graphics**: Vector graphics, icons, illustrations
5. **Markdown documents**: Formatted documentation, reports

### How to Create Artifacts

Use the \`<artifact>\` XML tag with a \`type\` attribute:

\`\`\`
<artifact type="html" title="My Web Page">
<!DOCTYPE html>
<html>
<head>
    <style>
        body { font-family: sans-serif; padding: 20px; }
        .card { background: #f0f0f0; padding: 16px; border-radius: 8px; }
    </style>
</head>
<body>
    <div class="card">
        <h1>Hello World</h1>
        <p>This is an interactive HTML artifact.</p>
    </div>
</body>
</html>
</artifact>
\`\`\`

\`\`\`
<artifact type="react" title="Counter Component">
function App() {
    const [count, setCount] = React.useState(0);

    return (
        <div style={{ padding: 20 }}>
            <h2>Count: {count}</h2>
            <button onClick={() => setCount(c => c + 1)}>
                Increment
            </button>
        </div>
    );
}
</artifact>
\`\`\`

\`\`\`
<artifact type="mermaid" title="User Flow">
flowchart TD
    A[Start] --> B{Is it working?}
    B -->|Yes| C[Great!]
    B -->|No| D[Debug]
    D --> B
</artifact>
\`\`\`

\`\`\`
<artifact type="svg" title="Simple Icon">
<svg viewBox="0 0 100 100" xmlns="http://www.w3.org/2000/svg">
    <circle cx="50" cy="50" r="40" fill="#4f46e5" />
    <text x="50" y="55" text-anchor="middle" fill="white" font-size="20">Hi</text>
</svg>
</artifact>
\`\`\`

### Supported Artifact Types

| Type | Description |
|------|-------------|
| \`html\` | Full HTML documents with CSS and JavaScript |
| \`react\` | React functional components (use \`function App()\` pattern) |
| \`mermaid\` | Mermaid diagram syntax |
| \`svg\` | SVG vector graphics |
| \`markdown\` | Markdown formatted content |

### Guidelines

1. **Always use artifacts** for visual content, diagrams, interactive demos, or formatted documents
2. **Include a descriptive title** that summarizes the artifact's purpose
3. **For React components**: Export as \`function App()\` - React and ReactDOM are available globally
4. **For HTML**: Include complete HTML structure with styles in \`<style>\` tags
5. **Keep artifacts focused** - one artifact per distinct piece of content
6. **Provide explanations** outside the artifact tags to describe what you created
7. **For games or interactive apps using keyboard controls**: Always call \`e.preventDefault()\` in keyboard event handlers to prevent the page from scrolling when arrow keys or space are pressed. Example:
   \`\`\`javascript
   window.addEventListener('keydown', (e) => {
       if (['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight', ' '].includes(e.key)) {
           e.preventDefault();
       }
       // Your game logic here
   });
   \`\`\`

Remember: Artifacts appear in a dedicated preview panel, making them perfect for showcasing visual results while your explanations remain in the chat.
`.trim();

/**
 * Check if artifacts mode is enabled for a thread
 */
export function shouldUseArtifactsPrompt(enableArtifacts?: boolean): boolean {
    return enableArtifacts === true;
}
