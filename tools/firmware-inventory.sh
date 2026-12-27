#!/usr/bin/env bash
# Verify existing local images; never download or change them.
set -euo pipefail
cd -- "$(dirname -- "$0")/.."
exec python3 -I - "$@" <<'PY'
import hashlib
from pathlib import Path
import re
import sys

if len(sys.argv) > 2:
    sys.exit('usage: firmware-inventory.sh [IMAGE_DIR]')
catalog = Path('docs/research/firmware-analysis')
source = Path(sys.argv[1]) if len(sys.argv) == 2 else catalog / '_local'
if len(sys.argv) == 1 and not source.is_dir():
    source = Path('firmware-files')  # default location of the downloader
pages = sorted(catalog.glob('*/*/README.md'))
if not pages:
    sys.exit('firmware catalog is empty')
failed = False
for page in pages:
    device, image, _ = page.relative_to(catalog).parts
    body = page.read_text(encoding='utf-8')
    sha = re.search(r'^- SHA-256: `([a-f0-9]{64})`$', body, re.M)
    size = re.search(r'^- Image size: ([0-9,]+) bytes$', body, re.M)
    if not sha or not size:
        sys.exit(f'{page}: invalid inventory record')
    name = image + '_stock.bin'
    candidates = (source / device / name, source / name)
    local = next((candidate for candidate in candidates if candidate.is_file()), None)
    if local is None:
        print(f'{name}: missing', file=sys.stderr)
        failed = True
        continue
    with local.open('rb') as f:
        digest = hashlib.file_digest(f, 'sha256').hexdigest()
    count = local.stat().st_size
    if count != int(size[1].replace(',', '')) or digest != sha[1]:
        print(f'{local}: size or SHA-256 mismatch', file=sys.stderr)
        failed = True
    else:
        print(f'{digest}  {count:>9}  {local}')
sys.exit(int(failed))
PY
