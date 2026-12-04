# @wasync/ui

Shared shadcn-style components (`button`, `card`, `badge`, `input`, `switch`), `cn()` and the design tokens,
used by `apps/web` (desktop and web app, admin area included). Shipped as source: each app's Vite build compiles it.

```ts
import { Button } from "@wasync/ui/button";
```
```css
@import "tailwindcss";
@import "@wasync/ui/tokens.css";
@source "../../../packages/ui/src"; /* path from the app's src/ */
```
