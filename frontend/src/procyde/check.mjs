// Checks that all patches still fit the upstream files.
import { checkPatches } from './plugin.mjs'

const errors = checkPatches()
errors.forEach((error) => console.error(error))
if (errors.length > 0) process.exit(1)
console.log('frontend patches: all fit')
