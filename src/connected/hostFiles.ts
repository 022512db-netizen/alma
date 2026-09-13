/** Host paths are not paths on the connected office PC. */
export function normalizeHostFilePath(value: string): string {
    if (!value.startsWith('file:')) return value;
    const url = new URL(value);
    let path = decodeURIComponent(url.pathname);
    if (/^\/[A-Za-z]:\//.test(path)) path = path.slice(1);
    return url.hostname && url.hostname !== 'localhost' ? `//${url.hostname}${path}` : path;
}

export async function fetchHostFile(path: string, base: string): Promise<Blob> {
    const response = await window.fetch(`${base}/api/files-abs-binary?path=${encodeURIComponent(normalizeHostFilePath(path))}`);
    if (!response.ok) throw new Error(`Download failed (${response.status})`);
    return response.blob();
}

export async function downloadHostFile(path: string, base: string): Promise<true> {
    const url = URL.createObjectURL(await fetchHostFile(path, base));
    const anchor = document.createElement('a');
    anchor.href = url;
    anchor.download = normalizeHostFilePath(path).split(/[\\/]/).pop() || 'download';
    try {
        document.body.append(anchor);
        anchor.click();
    } finally {
        anchor.remove();
        window.setTimeout(() => URL.revokeObjectURL(url), 60_000);
    }
    return true;
}

export async function readHostFileAsDataUrl(path: string, base: string) {
    try {
        const blob = await fetchHostFile(path, base);
        const dataUrl = await new Promise<string>((resolve, reject) => {
            const reader = new FileReader();
            reader.onload = () => resolve(String(reader.result));
            reader.onerror = () => reject(reader.error || new Error('Unable to read host file'));
            reader.readAsDataURL(blob);
        });
        return { success: true, dataUrl };
    } catch (error) {
        return { success: false, error: error instanceof Error ? error.message : String(error) };
    }
}
