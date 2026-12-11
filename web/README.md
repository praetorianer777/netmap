# netmap web interface

React, Tailwind CSS and React Flow, built with Vite; ELK lays out the map.
The Go package in this folder embeds the build into the netmap executable.

```sh
npm ci
npm test        # Vitest; also writes vitest.json for scripts/evidence.sh
npm run build   # type-checks, then builds into dist/app
npm run e2e     # Playwright on the build; writes playwright.json
npm run dev     # dev server; /api goes to a netmap on 127.0.0.1:8080
```

`dist/app` is not tracked. Without it the executable serves the tracked
placeholder in `dist/placeholder`, so the Go build, vet and tests need no
node. CI builds the frontend before the Go steps, so released executables
carry the real interface.

A test that proves a requirement calls `verifies(ctx, "<KEY>")` from
`src/test/req.ts`, the counterpart of `req.Verifies` in Go. CI passes
`vitest.json` to `scripts/evidence.sh`, which adds those tests to the
`requirement-evidence` artifact.

End-to-end tests live in `e2e` as `*.e2e.ts` and run in Chromium against
`vite preview`, so build first (`npx playwright install chromium` once).
They stub `/api/v1/graph` with `page.route`. One proves a requirement with
the annotation `{type: 'netmap-requirement', description: '<KEY>'}`; CI
passes `playwright.json` to `scripts/evidence.sh` as well.
