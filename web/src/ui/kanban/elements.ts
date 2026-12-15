/**
 * Keeps `id`'s element in `elements` and returns its release, for a ref callback to return as its
 * cleanup (React 19 calls it when the element leaves). The release takes out only the element it put
 * there, so a card mounted afresh elsewhere before the old one leaves keeps its entry.
 */
export function track<E>(elements: Map<string, E>, id: string, element: E): () => void {
  elements.set(id, element);
  return () => {
    if (elements.get(id) === element) elements.delete(id);
  };
}
