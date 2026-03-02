# Repository Guidelines

## Project Structure & Module Organization
This repository is a Vite + React + TypeScript app rooted at `D:/deep`.
- App entry: `index.tsx`, `App.tsx`, `index.html`, `index.css`.
- UI components: `components/` (including `components/settings/` for settings panels).
- State and orchestration hooks: `hooks/` (`useAppLogic`, `useDeepThink`, `useChatSessions`).
- Domain/service logic: `services/deepThink/` (manager, expert, prompts, synthesis) and `services/utils/`.
- Shared types and utilities: `types.ts`, `utils.ts`, `config.ts`, `api.ts`, `interceptor.ts`, `logger.ts`.

Keep UI, state, and service responsibilities separated; avoid placing business logic directly in presentational components.

## Build, Test, and Development Commands
- `npm install`: install dependencies.
- `npm run dev`: start local Vite dev server (configured for port `3000`).
- `npm run build`: run TypeScript/Vite production build validation.
- `npm run preview`: preview the built app locally.

No `npm test` script is currently defined. Use `npm run build` as the minimum pre-PR quality gate.

## Coding Style & Naming Conventions
- Language: TypeScript with React function components.
- Indentation: 2 spaces; keep semicolons and single-quote imports consistent with existing files.
- Components: `PascalCase` filenames (for example, `ChatArea.tsx`).
- Hooks: `useXxx` naming in `hooks/` (for example, `useDeepThinkState.ts`).
- Utilities/services: descriptive camelCase exports; keep files focused on one responsibility.
- Use `@/*` path alias when it improves readability over deep relative imports.

Follow KISS/DRY: extract repeated logic into hooks or `services/` utilities instead of duplicating in multiple components.

## Testing Guidelines
Automated tests are not yet configured in this snapshot. When adding tests, prefer Vitest + React Testing Library with colocated names like `Component.test.tsx` or `module.test.ts`. Prioritize coverage for:
- `services/deepThink/*` orchestration logic,
- critical hooks,
- user-visible chat and settings flows.

## Commit & Pull Request Guidelines
Git history is not available in this workspace snapshot, so use Conventional Commits:
- `feat: add retry handling for synthesis requests`
- `fix: prevent empty query submission`

PRs should include:
- clear problem/solution summary,
- linked issue/task ID,
- validation steps (`npm run build`, manual flow checks),
- screenshots or short recordings for UI behavior changes,
- notes for config/env updates (for example, `.env.local` keys).

## Security & Configuration Tips
- Store secrets in `.env.local` (for example, `GEMINI_API_KEY`); never commit secret values.
- Review proxy-related changes in `vite.config.ts` carefully, especially dynamic target forwarding headers.
