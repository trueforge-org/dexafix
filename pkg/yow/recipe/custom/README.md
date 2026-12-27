# DexaFix's own firmware recipes

One `<id>.json` file per recipe (`DexaFix-recipe-v1`), changed only by pull request. None ships yet.

Write the model, the base (`stock` or `yow`) and the writes, leave the hashes and the output size out,
then let `go run ./tools/yowfirmware seal <file> --stock-dir <dir>` fill them. A recipe may only change
bytes of the application section, never a version word or a checksum. The format is described in
`docs/developer/24-yow-server-patching-plan.md`.
