# AllocWatch web

The landing page, the report viewer, and the run history. It is a Next.js app with a static export, so the build is plain files and needs no Node server.

```bash
npm install
npm run dev
```

Development runs on port 3000 and sends `/api` to the Go server on `127.0.0.1:8080`.

| Page | What it shows |
| --- | --- |
| `index.html` | The landing page. |
| `report.html` | A `report.json` you drop on it. It needs no server. |
| `sample.html` | The sample report. |
| `history.html` | Every repository on the server. |
| `repo.html?name=owner/name` | One repository: a benchmark over time, and its runs. |
| `run.html?repo=owner/name&id=6` | One run with its full report. |

## Build

```bash
npm run build
```

The files land in `dist`. `scripts/finish-export.mjs` runs after `next build` and does two things:

- It moves the inline scripts that Next.js writes into files, because the Go server's content policy only allows scripts from files. The build stops if a page still has an inline script, style, or event handler. Use a class or an SVG attribute instead of `style`.
- It moves `_next` under `assets`, the folder the Go server lets browsers cache for good.

Link to a page by its file name, such as `report.html`. The Go server does not add the extension.

`src/sample-report.json` and `src/sample-history.json` are real output from the demo. Replace them with a new run when the schema changes.
