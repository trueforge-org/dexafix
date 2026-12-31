#!/bin/sh
# Build the WBS08 3201 owner-host injection module.
# Requires arm-none-eabi-gcc, arm-none-eabi-ld, arm-none-eabi-objcopy and arm-none-eabi-nm.
# Writes owner_host.bin (linked at 0xcd2f4) beside this script.
set -eu
cd "$(dirname "$0")"
CFLAGS='-mcpu=cortex-m4 -mthumb -mabi=aapcs -Os -ffreestanding -fno-builtin -nostdlib
  -fno-asynchronous-unwind-tables -fno-unwind-tables -fno-exceptions -fno-common
  -fno-tree-loop-distribute-patterns -Wall -Wextra -Werror'
arm-none-eabi-gcc $CFLAGS -c owner_host.c -o owner_host.o
arm-none-eabi-gcc -mcpu=cortex-m4 -mthumb -c hooks.S -o hooks.o
arm-none-eabi-ld -T link.ld owner_host.o hooks.o -o owner_host.elf
arm-none-eabi-objcopy -O binary owner_host.elf owner_host.bin
size=$(wc -c < owner_host.bin)
if [ "$size" -gt 4092 ]; then
    echo "owner_host.bin is $size bytes, more than the 4092 available" >&2
    exit 1
fi
echo "owner_host.bin: $size bytes"
arm-none-eabi-nm -n owner_host.elf | grep -E ' wbs08_'
