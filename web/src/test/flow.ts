import { waitFor } from '@testing-library/react';
import { expect } from 'vitest';

/**
 * Waits until a React Flow node takes mouse input. React Flow renders a node
 * before its passive effects run, and those effects bind d3-drag to the node
 * and hand onNodesChange to its store, so a drag or click before then is lost:
 * the node neither moves nor becomes selected. They run in one flush, so the
 * drag binding, which d3 keeps in the element's __on, stands for all of them.
 */
export async function interactive(node: Element): Promise<void> {
  await waitFor(() =>
    expect((node as Element & { __on?: { type: string; name: string }[] }).__on).toContainEqual(
      expect.objectContaining({ type: 'mousedown', name: 'drag' }),
    ),
  );
}
