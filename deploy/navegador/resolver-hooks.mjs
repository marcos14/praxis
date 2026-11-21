// Resolve hook of resolver.mjs: when "@playwright/test" (or a subpath) is not found from the
// importing file, resolve it again from the platform's global node_modules (NAVEGAR_GLOBAL).
import {pathToFileURL} from 'node:url';
import path from 'node:path';

const global = process.env.NAVEGAR_GLOBAL;

export async function resolve(specifier, context, next) {
  try {
    return await next(specifier, context);
  } catch (e) {
    if (!global || e?.code !== 'ERR_MODULE_NOT_FOUND' || !/^@playwright\/test(\/|$)/.test(specifier)) throw e;
    return next(specifier, {...context, parentURL: pathToFileURL(path.join(global, 'navegar.js')).href});
  }
}
