/* Link the WBS08 owner-host module at the start of the 4096-byte expansion inserted at the
 * end of the stock application section: section offset 0xc92f4, VA 0x4000 + 0xc92f4 =
 * 0xcd2f4. The last four bytes (VA 0xce2f0) are reserved for the new runtime version word,
 * so the module must stay at or below 4092 bytes. */
ENTRY(wbs08_wpp_hook)
SECTIONS {
    . = 0xcd2f4;
    .text : {
        *(.text*)
        *(.rodata*)
    }
    /DISCARD/ : {
        *(.ARM.exidx*)
        *(.ARM.extab*)
        *(.comment*)
        *(.ARM.attributes*)
    }
}
