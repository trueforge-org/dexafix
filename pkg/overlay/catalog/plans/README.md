# Overlay plans

Overlay plans live here as `<plan id>.json` files in the `DexaFix-overlay-plan-v1` format, one plan
per file. The catalog is embedded in the server; plans are supplied by code and cannot be uploaded.

There are no real model plans yet: an offset belongs to one exact recipe output and is added only
after it has been verified on that output. Tests use synthetic plans; the Admin page shows an empty
catalog cleanly.
