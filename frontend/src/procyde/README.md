# Frontend changes of the fork

Everything the fork removes from the upstream frontend is in this directory, so
upstream files stay unchanged and rebases stay simple. `vite.config.js` loads
`plugin.mjs`, which does two things at build time:

- **Modules** (`modules` in `changes.mjs`) are replaced by a file in this
  directory, for example the Algolia client and the licence badge.
- **Patches** (`patches` in `changes.mjs`) replace short pieces of text in an
  upstream file.

A patch whose text no longer occurs exactly as often as expected stops the
build and names the file and the reason, so nothing comes back unnoticed after
an update. Check it without a build:

```bash
node frontend/src/procyde/check.mjs
```
