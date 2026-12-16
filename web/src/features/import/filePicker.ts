// The browser's file chooser, opened from the design system's Button (docs/SPEC.md R-5.1.20): a file
// input made for the one choice and removed after it, so no raw control sits in the screen (R-5.1.6) and
// the button is what people and screen readers use (decision "File choice through a transient input").

/** Opens the file chooser for files of `accept`: the file chosen, or null when none was. */
export function chooseFile(accept: string): Promise<File | null> {
  return new Promise((resolve) => {
    // A chooser closed without a choice in a browser that fires no "cancel" leaves its input behind.
    for (const old of document.querySelectorAll('input[data-file-picker]')) old.remove();
    const input = document.createElement('input');
    input.type = 'file';
    input.accept = accept;
    input.hidden = true;
    input.dataset['filePicker'] = '';
    const done = (file: File | null) => {
      input.remove();
      resolve(file);
    };
    input.addEventListener(
      'change',
      () => {
        done(input.files?.[0] ?? null);
      },
      { once: true },
    );
    input.addEventListener(
      'cancel',
      () => {
        done(null);
      },
      { once: true },
    );
    document.body.append(input);
    input.click();
  });
}
