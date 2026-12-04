import { z } from 'zod'

// Zod probes `new Function` to enable JIT parsing, which the admin CSP forbids.
// Schemas read this setting when they are constructed, so main.tsx imports
// this module before anything that defines a schema.
z.config({ jitless: true })
