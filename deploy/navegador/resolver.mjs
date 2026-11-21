// Loaded by navegar (NODE_OPTIONS=--import) when the product has no @playwright/test of its own:
// lets ES module suites import the platform's @playwright/test, which NODE_PATH gives only to
// CommonJS. Any other missing module still fails as usual.
import {register} from 'node:module';

register('./resolver-hooks.mjs', import.meta.url);
