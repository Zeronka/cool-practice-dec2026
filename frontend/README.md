# Messenger frontend

Frontend application built with React, TypeScript and Vite.

## Run locally

1. Start the backend from the `backend` directory on `localhost:3000`.
2. In another terminal, run:

```bash
cd frontend
npm ci
npm run dev
```

## Production build

```bash
npm run build
```



The current project snapshot's `backend/main.go` still only serves `Hello, World!`.
The database migration and auth middleware are present, but the HTTP route handlers
for `/api/v1/users`, `/api/v1/auth/login`, `/api/v1/chats`, and `/api/v1/messages`
are not registered in `main.go` yet. The frontend proxy is configured, but live
registration, login, chat and message operations will work only after those
backend routes are implemented and mounted.

## Frontend routes

- `/#/login` and `/#/register` open the corresponding public form.
- `/#/chats` opens the conversations list, and `/#/chats/<id>` opens a chat directly.
- `/#/people` opens the contacts picker. Selecting a person opens the chat by the ID returned by the API.

Chat links and browser Back/Forward work without server rewrite rules because the route is in the URL fragment. Private routes require a session.

## Browser smoke tests

Start Vite with `npm run dev -- --host 127.0.0.1 --port 4174` in `frontend`.
From the same directory in a second terminal, run `node --test tests/issues-11-25.smoke.cjs`.
The test uses Playwright to intercept API requests, so it does not require a live backend.

If Playwright is provided outside the project, set `PLAYWRIGHT_MODULE` to the
absolute path of its package directory. Set `CHROME_PATH` to your Chrome/Chromium
executable if you are not using Playwright's bundled browser. `BASE_URL` can override
`http://127.0.0.1:4174` to point the test at a different local frontend.
