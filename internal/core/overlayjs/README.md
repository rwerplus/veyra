# Trusted, local JavaScript configuration preview

Clash Verge Rev's scripting convention is `function main(config, profileName)`
returning the modified configuration object. This adapter supports that
convention using an independent goja runtime per preview. Input/output are
native JSON objects, not a conversion between Mihomo, sing-box, and Xray.
Scripts operate on the configuration for the explicitly selected core only;
the caller must validate the returned document with that core's native
safety checks and real core validation before saving or starting anything.
A failed preview never changes the original config. No automatic execution
from remote subscriptions, imported scripts or downloaded profiles.

## Integration

- Require a deliberate trust/preview confirmation and call
  `overlayjs.Preview(ctx, overlayjs.Request{Config: rawNativeJSON,
  Script: script, ProfileName: name, Trusted: true})`.
- In the desktop executable entrypoint, before initializing GUI, daemon,
  settings, or databases, dispatch the exact `overlayjs.WorkerArg` to
  `os.Exit(overlayjs.ServeWorker(os.Stdin, os.Stdout))`.
- Preview spawns only the current executable, without shell/remote args, and
  communicates over bounded private child stdin/stdout. The worker does not
  persist or apply output, and stderr/JS exceptions are not logged. UI may
  choose to display the returned preview after warning it contains private
  config/node credentials.
- This feature does not execute YAML strings or Clash Verge overwrite syntax
  directly. The caller must parse the native YAML as strict JSON first, retain
  all supported fields, and reject non-JSON YAML features rather than silently
  discarding them. A sing-box or Xray script cannot be presumed to work on
  Mihomo or vice versa.

## Security and limitations

- No Go host values or callable objects are exposed: only a JSON-created JS
  object and optional primitive profile-name string. No NodeJS `require`,
  process, fetch, filesystem, network, timers or module/event-loop loader.
  Console methods are no-op to avoid logging credentials. Source maps are
  explicitly disabled so comments cannot trigger source-map filesystem reads.
- Script 64 KiB, native configuration 1 MiB input/output, bounded JSON
  structure, safe numeric conversion (IEEE-754 safe integers and lossless
  decimal roundtrip; no silent rounding of larger values), no duplicate
  case-ambiguous keys, unpaired surrogate escapes, invalid output, missing
  main, or getter/function/symbol/cycle/nonfinite output.
- A two-second Goja interrupt and 256 function-call depth limit are combined
  with a five-second parent process deadline. The latter kills the worker
  even if an engine built-in does not observe VM interruption. No persistent VM.
- A separate process uses Go's 96 MiB soft GC memory limit, **not a hard OS
  memory cap or full security sandbox**. An attacker can still create costly
  allocations, cause OS memory pressure, or exploit a runtime implementation
  bug. Require explicit trust and hand-written/local scripts only. Do not
  run arbitrary external scripts, even if manually imported, without separate
  OS-level filesystem/network/memory isolation and a security review.
- No promise/async result, browser APIs or complete Node/Clash compatibility
  is claimed. A script returning a Promise rather than a plain object is rejected.
- Parent cancellation kills the worker. A worker process could still survive
  a parent process crash until its own VM interrupt; native built-ins are not
  guaranteed interruptible, so platform job objects/process containment remain
  future hardening. No untrusted script feature should be advertised.

Primary upstream references:
- [Clash Verge Rev script documentation](https://github.com/clash-verge-rev/clash-verge-rev.github.io/blob/main/docs/guide/script_old.md)
- [Clash Verge Rev script engine implementation](https://github.com/clash-verge-rev/clash-verge-rev/blob/dev/src-tauri/src/enhance/script.rs)
- [Goja runtime / interruption](https://github.com/dop251/goja)
- [Goja sandbox limitation](https://github.com/dop251/goja/issues/85)
