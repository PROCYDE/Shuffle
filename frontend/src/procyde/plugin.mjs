import { readFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { modules, patches } from './changes.mjs'

const here = dirname(fileURLToPath(import.meta.url))
const src = resolve(here, '..')

// applyPatches returns the patched text of an upstream file, given by its path
// below src, and throws if a patch does not fit any more.
export const applyPatches = (file, text) => {
  for (const { find, replace, count = 1, why } of patches[file] ?? []) {
    const found = text.split(find).length - 1
    if (found !== count) {
      throw new Error(
        `src/procyde/changes.mjs: ${file}: "${why}": expected ${count} match(es), found ${found}. ` +
          'Upstream changed this place, adapt the patch.',
      )
    }
    text = text.replaceAll(find, () => replace)
  }
  return text
}

// checkPatches applies all patches to the files on disk.
export const checkPatches = () => {
  const errors = []
  for (const file of Object.keys(patches)) {
    try {
      applyPatches(file, readFileSync(join(src, file), 'utf8'))
    } catch (error) {
      errors.push(error.message)
    }
  }
  return errors
}

export default function procyde() {
  return {
    name: 'procyde',
    enforce: 'pre',
    // Files that are never imported would not be checked by transform.
    buildStart() {
      const errors = checkPatches()
      if (errors.length > 0) this.error(errors.join('\n'))
    },
    resolveId(id) {
      const module = modules.find(({ match }) => match.test(id))
      return module ? join(here, module.use) : null
    },
    transform(code, id) {
      const path = id.split('?')[0]
      if (!path.startsWith(src + '/')) return null
      const file = path.slice(src.length + 1)
      return patches[file] ? { code: applyPatches(file, code), map: null } : null
    },
  }
}
