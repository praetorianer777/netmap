import { it } from 'vitest';
import { verifies } from '../test/req';

it('shows the panel', (ctx) => {
  verifies(ctx, 'DEMO-R5');
});
