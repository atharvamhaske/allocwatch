# AllocWatch web

The landing page, the report viewer, and the run history.

```bash
npm install
npm run dev
```

- `#/report` opens a `report.json` in the browser. It needs no server.
- `#/history` reads the AllocWatch server. In development, `/api` goes to `127.0.0.1:8080`.

`src/sample-report.json` and `src/sample-history.json` are real output from the demo. Replace them with a new run when the schema changes.
