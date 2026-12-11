import type { TestContext } from 'vitest';

declare module 'vitest' {
  interface TaskMeta {
    requirements?: string[];
  }
}

/**
 * Marks the running test as proof of a requirement, like req.Verifies in the
 * Go tests. The key lands in the test's meta, which the JSON reporter writes
 * out for scripts/evidence.sh, and in the log as "netmap-requirement: <KEY>".
 */
export function verifies(ctx: TestContext, key: string): void {
  ctx.task.meta.requirements = [...(ctx.task.meta.requirements ?? []), key];
  console.log(`netmap-requirement: ${key}`);
}
