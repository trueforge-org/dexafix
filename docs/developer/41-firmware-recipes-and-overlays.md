# Firmware recipes and overlays

A **recipe** turns stock firmware into an image the server can send to a scale or Sleep mat. YOW's recipes and DexaFix's recipes are both recipes. Who wrote one is provenance, not a different kind of object.

Some changes depend on the deployment rather than the firmware: which CA a scale trusts, for example. Copying a whole recipe for each operator's CA would separate one change from its reason. Those changes are **overlays**.

## Terms

| Term | Meaning |
| --- | --- |
| Recipe | A defined change from stock firmware to an image. A recipe may build on stock or on another recipe. |
| Overlay plan | A description, for one exact recipe output, of one replaceable site and the rules for replacing it. It belongs to the code and is versioned with the recipe. |
| Overlay content | Immutable public data, identified by its digest, offered as a replacement. It is not tied to a recipe. |
| Overlay | A validated binding of one plan to one content digest. A plan without chosen content creates no overlay. |
| Overlay build | A recipe output with selected overlays applied. Its record names the recipe, plan versions, content digests and final image hash. |

Plans do not change an image by themselves. Selecting an overlay for a build does. An overlay applies only to its plan's recipe output, never to stock or to another recipe. Selected overlays address the same recipe output; they are not applied one after another. Sites or integrity fields that overlap make the selection a conflict.

## Replacing a trust anchor

The analysed stock HTTPS scales have one self-signed Ed25519 CA certificate, not a general certificate store. The application refers to it with a pointer and a length. An overlay can replace that certificate and update the reference. This is practical because no code has to move.

The plan records the reference, the existing certificate's digest and the model verifier's limits. The replacement must be a CA certificate the verifier accepts. The stock verifiers accept Ed25519 and use small TLS record buffers, so a public RSA CA is not interchangeable with the embedded one.

An overlay replaces the CA and nothing else. Whether the scale checks certificates is the recipe's business, and the overlay leaves it as the recipe has it. YOW's recipes switch the check off when an own server is set, so with `yow103` the scale carries our CA but **does not check the server against it**. Do not present this overlay as protection against an impostor server.

If a certificate is shorter or the same size as the original, it can occupy the original bytes. A longer one needs a checked, unused and loaded part of the image; appending beyond the part the firmware loads would make the pointer invalid. Repairing enclosing checksums and reading the changed reference back are part of the replacement.

Replacing a CA does not prove that the operator's TLS server has a leaf signed by it that fits the scale's record limit. That remains a deployment check, and it has not been tried on real scales.

## State of the implementation

The overlay domain and the trust-anchor adapter exist in `pkg/overlay` and
`pkg/overlay/x509anchor`. Content is validated before an image is needed; a selected overlay must
have content, must match the exact recipe output and cannot overlap another selected overlay. A
failed replacement returns no image. The adapter checks pointer, length and original certificate
digest, and supports only an Ed25519 self-signed CA in place or in a declared relocation region
whose original bytes have a recorded digest.

Applying overlays through `pkg/yow/patch` recomputes the container checksums and hashes the repaired
image.

The plans are `pkg/overlay/catalog/plans/<model>/<stock version>/<recipe id>-ca.json`. Offsets are in
the image file that the recipe gives:

| Model | Recipe | CA | Certificate at | Pointer and length at |
| --- | --- | --- | --- | --- |
| WBS13 | `yow103` | `CN=WBS13` | `0xA1C4F` | `0x7B5F0` |
| WBS08 | `df1` | `CN=WBS08` | `0xC853E` | `0x926E0` |
| WSM02 | `ot105`, `ot129` | `CN=WSM02` | `0x78EF5` | `0x5BC90` |
| WSM02 | `ot105`, `ot129` | `CN=WUP01` | `0x6A9C0` | `0x59AE0` |

Each CA is referred to from one place and fills 230 bytes with other data right behind it, so a
replacement has at most 230 bytes. The WBS08 `df2` recipe is not in this table yet; its CA offset
and pointers are those of `df1` plus the 4096-byte application expansion.

The Sleep mat's image holds two CAs. Each has a plan of its own (`<recipe id>-ca` and
`<recipe id>-ca-wup01`), so each can be on or off without the other. What the mat uses `CN=WUP01` for
is not known.

The content for these plans is the CA that `dexafix secrets init` already made for this deployment:
`devices/<model>/ca.pem` in the host directory, with `devices/wup01/ca.pem` for the mat's second CA.
Its server certificate is next to it. Nothing new is generated. `TestEachCAOfARealImageIsReplacedOnItsOwn`
runs `secrets init`, takes those files and tries every combination of the plans of a recipe.

`TestTheRealImagesTakeOurCA` (set `DEXAFIX_TEST_FIRMWARE_DIR` to a directory with the stock images as
`<sha256>.bin`) builds each recipe, replaces the CA and finds that only the certificate, its length
and the container's checksums changed, and that the image passes inspection. It skips without the
images, so CI does not run it.

`secrets init` also puts the certificates of those CAs, never their keys, in one file `device_cas` in
the api directory, and `serve api --device-cas-file` reads it. The administrator's overlay library is at Admin -> Overlays (`/admin/overlays`). It lists the
catalog's plans and the content library, validates uploaded content as one bounded X.509
certificate (never a private key) and stores each plan's binding with its plan version and recipe
output hash. The CAs that `dexafix secrets init` makes for `devices/<model>` are registered in the
library with source `init` and shown preselected on the matching plans; each plan is an independent
switch, off by default, and init content cannot be deleted while it is supplied. Plans are loaded
strictly from the embedded catalog in `pkg/overlay/catalog/plans`; there is no plan upload.
**A switch that is on does not change an image yet**: building with the chosen overlays is still to
come. No real device has tried a replaced CA.
