// Copying text to the clipboard, for the copy buttons (an integration's token, an outreach draft).

/**
 * Copies the text to the clipboard: true when it was, false when the browser refused (an insecure
 * context or a denied permission; the caller says to copy it by hand).
 */
export async function copy(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    return false;
  }
}
