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

The plan records the reference, the existing certificate's digest and the model verifier's limits. The replacement must be a CA certificate the verifier accepts. The stock verifiers accept Ed25519 and use small TLS record buffers, so a public RSA CA is not interchangeable with the embedded one. A plan belongs only to a recipe that keeps certificate verification: disabling the verifier leaves nothing to replace.

If a certificate is shorter or the same size as the original, it can occupy the original bytes. A longer one needs a checked, unused and loaded part of the image; appending beyond the part the firmware loads would make the pointer invalid. Repairing enclosing checksums and reading the changed reference back are part of the replacement.

Replacing a CA does not prove that the operator's TLS server has a leaf signed by it that fits the scale's record limit. That remains a deployment check, and it has not been tried on real scales.

## State of the implementation

The overlay domain and the trust-anchor adapter exist in `pkg/overlay` and
`pkg/overlay/x509anchor`. Content is validated before an image is needed; a selected overlay must
have content, must match the exact recipe output and cannot overlap another selected overlay. A
failed replacement returns no image. The adapter checks pointer, length and original certificate
digest, and supports only an Ed25519 self-signed CA in place or in a declared relocation region
whose original bytes have a recorded digest.

Checksum repair belongs to the firmware container and is not yet wired in: applying an overlay to a
real recipe must recompute the container checksums before the result is offered for installation.
The administrator library, selection in set-up and real model plans are also still to
come. No real scale has tried a replaced anchor.
