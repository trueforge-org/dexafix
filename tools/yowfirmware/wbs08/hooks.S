/*
 * Assembly entry points for the WBS08 3201 owner-host patch.
 * Linked at 0xcd2f4 with owner_host.c; see link.ld and build.sh.
 */
    .syntax unified
    .thumb

    .section .text.wpp_hook, "ax"
    .global wbs08_wpp_hook
    .thumb_func
    .type wbs08_wpp_hook, %function
/* Replaces the helper-chain call at VA 0x49860:
 *   r0 = WPP context (base + 0x358), r1 = command, r2 = payload, r3 = length.
 * Command 0x170 is handled here; every other command goes to the stock helper at 0x4a948. */
wbs08_wpp_hook:
    movw    r12, #0x170
    cmp     r1, r12
    beq     .Lowner
    ldr     r12, =0x4a949
    bx      r12
.Lowner:
    push    {r4, lr}
    mov     r1, r2                  /* payload */
    mov     r2, r3                  /* length */
    bl      wbs08_wpp_handle
    pop     {r4, pc}

    .section .text.gate_hook, "ax"
    .global wbs08_restricted_gate
    .thumb_func
    .type wbs08_restricted_gate, %function
/* Called from the patched restricted-WPP gate at VA 0x49894, where the command is in r5
 * rather than r0. Moves it into the argument register and tail-calls the C check, keeping
 * the return address in lr. */
wbs08_restricted_gate:
    mov     r0, r5
    b.w     wbs08_restricted_continue

    .section .text.scheme_hook, "ax"
    .global wbs08_scheme_entry
    .thumb_func
    .type wbs08_scheme_entry, %function
/* Replaces VA 0x4d2a0..0x4d2b5 in the URL builder. It chooses the scheme format string
 * from the stored owner transport, falling back to the stock 7th argument, then sets up
 * the original snprintf call at 0x4d2b6. r8 (the URL path) and r4..r11 are preserved. */
wbs08_scheme_entry:
    push    {r4, lr}
    add     r4, sp, #8              /* original frame pointer (sp at entry) */
    bl      wbs08_owner_transport
    cmp     r0, #1
    beq     .Lhttps
    cmp     r0, #0
    beq     .Lhttp
    ldr     r3, [r4, #0x230]        /* stock 7th argument: 1 means https */
    cmp     r3, #1
    beq     .Lhttps
.Lhttp:
    ldr     r2, =0xbd48f            /* "http://%s/%s" */
    b       .Largs
.Lhttps:
    ldr     r2, =0xbd481            /* "https://%s/%s" */
.Largs:
    add     r3, r4, #0x10           /* host buffer at sp + 0x10 */
    str     r8, [r4]                /* 5th snprintf argument (path) at sp + 0 */
    movw    r1, #0x1b8              /* destination size */
    add     r0, r4, #0x50           /* destination buffer */
    pop     {r4, lr}
    ldr     r12, =0x4d2b7
    bx      r12
    .ltorg
