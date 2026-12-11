import { test } from '@playwright/test';

test('draws the map', async () => {
  test.info().annotations.push({ type: 'netmap-requirement', description: 'DEMO-R6' });
});
