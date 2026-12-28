# functions.md — function inventory (WBS13 stock 1311)

The image has **no symbol table**; every function name is a Ghidra `FUN_<addr>`
placeholder. The authoritative, complete per-function list — address, body
ranges (hence size), decompile status and the SHA-256 of each pseudocode file —
is in each section's `decompiled/<section>/decompile-index.json`. This page
derives from those indexes and adds **inferred names** from string
cross-references and **confirmed** purposes from read pseudocode.

## Coverage totals

| Section | Functions | Decompiled | Failed | External stubs | Notes |
|---|---|---|---|---|---|
| application | 2922 | 2922 (100%) | 0 | 0 | the product firmware (STM32 app core) |
| bootloader | 184 | 184 (100%) | 0 | 7 | 7 `EXTERNAL::EXT_FUN_2000xxxx` are SRAM import stubs, not bodies |
| wifi | 1531 | 1530 | 1 | 0 | third-party Broadcom/Cypress WLAN blob; `FUN_000200E0` fails (CFG runaway, see README) |
| wireless | — | — | — | — | opaque STM32 radio blob; no decompile dir (data/radio section) |

Function bodies are mostly small (application median ≈ 57 bytes; 133 functions
over 1 KiB). Below are the functions this analysis could name; the remaining
~2,460 application, ~160 bootloader and ~1,470 wifi functions are unlabeled leaf
and helper routines fully listed in the indexes.

## Confirmed and string-identified application functions

| Address | Size (B) | Inferred name / purpose | Confidence |
|---|---|---|---|
| 0x800ba38 | 2771 | refs: [CNLIB] Low bat ignore co_manager alarm | inferred (string xref) |
| 0x800c5e4 | 72 | refs: device setup screen %d unknown | inferred (string xref) |
| 0x800c750 | 233 | refs: [WiFi] ## ALLOC failed. %s: %d | inferred (string xref) |
| 0x800c84c | 1327 | refs: [MKD ASSERT]; [WiFi] ## CMD failed [%d]. %s: %d | inferred (string xref) |
| 0x800cdd0 | 125 | refs: [WiFi] ## ALLOC failed. %s: %d; [WiFi] ## CMD failed [%d]. %s: %d | inferred (string xref) |
| 0x800ce68 | 113 | refs: bsscfg:cur_etheraddr | inferred (string xref) |
| 0x800cef0 | 129 | refs: [MKD ASSERT]; bsscfg:cur_etheraddr | inferred (string xref) |
| 0x800d2b4 | 205 | refs: bsscfg:vndr_ie | inferred (string xref) |
| 0x800d8d0 | 85 | refs: mhd_wifi_enable_mfp | inferred (string xref) |
| 0x800d944 | 1332 | refs: [WiFi] ## CMD unsupported [%d]. %s: %d; bsscfg:sup_wpa; bsscfg:sup_wpa2_eapver | inferred (string xref) |
| 0x800e0f0 | 101 | refs: bsscfg:sup_wpa_tmo | inferred (string xref) |
| 0x800e25c | 25 | refs: failed to post AP link semaphore | inferred (string xref) |
| 0x800e6e8 | 1110 | refs: bsscfg:ssid; bsscfg:wpa_auth; bsscfg:wsec | inferred (string xref) |
| 0x800f7b4 | 269 | refs: bsscfg:event_msgs | inferred (string xref) |
| 0x800fb8c | 67 | refs: [WiFi] ## Interface NOT Ready | inferred (string xref) |
| 0x800fc38 | 157 | refs: [WiFi] ## IP input error | inferred (string xref) |
| 0x800fd40 | 99 | refs: [MHD ASSERT] | inferred (string xref) |
| 0x800fdb8 | 33 | refs: [MHD ASSERT] | inferred (string xref) |
| 0x800fff8 | 253 | refs: [WiFi] ## VERIFY failed [%d]. %s: %d | inferred (string xref) |
| 0x8010114 | 171 | refs: [WiFi] ## VERIFY failed [%d]. %s: %d | inferred (string xref) |
| 0x8010b44 | 81 | refs: [MHD] mac: %02x:%02x:%02x:%02x:%02x:%02x | inferred (string xref) |
| 0x8010ba0 | 67 | refs: [MHD_spi] host_platform_bus_init | inferred (string xref) |
| 0x8010c7c | 51 | refs: [MHD] dowm: already down; [MHD] down: unknown state %d | inferred (string xref) |
| 0x8010d7c | 231 | refs: [MHD] join: bad state %d; [MHD] join: bad wep key; [MHD] join: host_res=%d, wifim_res=%d | inferred (string xref) |
| 0x8010e84 | 93 | refs: [MHD] deinit: error %d; [MHD] iscan: bad state %d; [MHD] iscan: fail res=%d | inferred (string xref) |
| 0x8010f10 | 63 | refs: [MHD] if_init: bad state %d; [MHD] init error %d; [MHD] join_event_handler: unknown state %d | inferred (string xref) |
| 0x8011400 | 471 | refs: [INIT] Update cleanup reboot | inferred (string xref) |
| 0x8011680 | 357 | refs: [WEIGHT] Check calibration failed; [WEIGHT] Missing wcal param | inferred (string xref) |
| 0x801180c | 5 | refs: Invalid MUX selection. Use `board mux_list` to see; Runs the suizei BIA algorithm. | inferred (string xref) |
| 0x8011c6c | 918 | refs: weight = %i kg | inferred (string xref) |
| 0x8012138 | 45 | refs: [WEIGHT] Timeout wait for step down, force tare; [WEIGHT] wait for step down... | inferred (string xref) |
| 0x8012170 | 2594 | refs: [MODES] Baby detected; [MODES] Eyes closed mode on.; [MODES] Eyes closed on | inferred (string xref) |
| 0x80131f8 | 39 | refs: Tare done | inferred (string xref) |
| 0x8013244 | 75 | refs: Tare init done | inferred (string xref) |
| 0x8013424 | 481 | BIA fit (called by suizei compute) | confirmed (pseudocode) |
| 0x801361c | 833 | suizei BIA body-composition compute | confirmed (pseudocode) |
| 0x8013978 | 707 | refs: [WEIGHT] Choosing between:; [WEIGHT] user select :  | inferred (string xref) |
| 0x8013c60 | 337 | refs: [HANDLE_USERS] No user; baby_mode_enable=%d, baby_id_to_save=%d | inferred (string xref) |
| 0x8013e44 | 120 | refs: [SCALE] No screen list, skip measures | inferred (string xref) |
| 0x8013edc | 56 | refs: [TIME] Time is invalid | inferred (string xref) |
| 0x8013f1c | 136 | refs: [SCALE SCREEN FILTER] Unknown source: %d | inferred (string xref) |
| 0x8013fb8 | 93 | refs: [SCALE] Cap weight %dg -> %dg | inferred (string xref) |
| 0x8014024 | 17 | refs: [SCALE] Flash cache erased, invalidate last update | inferred (string xref) |
| 0x8014040 | 843 | refs: [SCALE_SCREEN] Not enough memory for partner scree | inferred (string xref) |
| 0x80143e8 | 225 | refs: [PREGNANCY] Unknown screen source %d id %d | inferred (string xref) |
| 0x80145c8 | 167 | refs: [EYE CLOSED] User ID not found in the DbLib. It sh | inferred (string xref) |
| 0x801495c | 228 | refs: [WBS13] Compile info: %s; [WBS13] Failed to create main task !!; [WBS13] Firmware version = %d | inferred (string xref) |
| 0x80149fc | 37 | refs: [FLASH] ERROR DETECTED ECCR=0x%08x | inferred (string xref) |
| 0x8014a90 | 39 | refs: Disable MCO output | inferred (string xref) |
| 0x8014abc | 1028 | refs: Disable LSCO output; Enable LSCO output; Enable MCO output | inferred (string xref) |
| 0x8015238 | 3618 | refs: [RRE FONTS] Unsupported font type (%i) | inferred (string xref) |
| 0x8016464 | 111 | refs: [TIME] Current timestamp: %us, %dh %dmin %dsec; [TIME] Waking up in: (%us - %us) = %us | inferred (string xref) |
| 0x80166a0 | 67 | refs: New bootloader version = %d  | inferred (string xref) |
| 0x8016744 | 43 | refs: [product_get_erase_flag] Something went wrong No I | inferred (string xref) |
| 0x8016984 | 99 | refs: [WEIGHT INIT] Local g %lu | inferred (string xref) |
| 0x8016fc0 | 55 | refs: [ADC] Get value only works with one channel | inferred (string xref) |
| 0x8017000 | 545 | refs: [ADC] Calib aborted, ADC not disabled; [ADC] ERR internal voltage not set; [ADC] Pin must be provided for external channels ( | inferred (string xref) |
| 0x8017590 | 161 | refs: [DMA] Invalid DMA configuration | inferred (string xref) |
| 0x80179e8 | 75 | refs: [GPIO] CANNOT ATTACH! | inferred (string xref) |
| 0x8017ee8 | 79 | refs: [LPTIM] LPTimer used but not initialized | inferred (string xref) |
| 0x801807c | 211 | refs: [LPTIM] Error, the requested LPtimer is not suppor; [LPTIM] Warining, trying to disable an already dis | inferred (string xref) |
| 0x8018174 | 230 | refs: [PWM] Error, the timer linked with the PWM is not ; [PWM] Unknown channel | inferred (string xref) |
| 0x8018890 | 53 | refs: [RCC] Error, unable to turn off the requested cloc | inferred (string xref) |
| 0x8018a68 | 69 | refs: [RCC] Error, trying to stop an already stopped clo | inferred (string xref) |
| 0x8018c80 | 251 | refs: [RTC][WARN] IRQ fired ISR=0x%08lx | inferred (string xref) |
| 0x8018ed0 | 137 | refs: [RTC][WARN] tpr=%lu ignored (unavailable on STM32) | inferred (string xref) |
| 0x8018f90 | 123 | refs: [RTC][WARN] Alarm out of range %lu > %d | inferred (string xref) |
| 0x8019414 | 80 | refs: [QSPI] No xfer!! | inferred (string xref) |
| 0x801951c | 455 | refs: [TIMER] Support not implemented | inferred (string xref) |
| 0x8019a58 | 83 | refs: [WDOG] Err %d range %d-%d | inferred (string xref) |
| 0x8019b9c | 241 | refs: wpan SysStatusNot = %d | inferred (string xref) |
| 0x8019cfc | 201 | refs: Start wpan processing thread; [WPAN] No Wireless FW !! BLE will not work | inferred (string xref) |
| 0x8019f00 | 185 | refs: [WPAN] Not enough memory | inferred (string xref) |
| 0x801a59c | 71 | refs: %d, id=%u, secret=%s | inferred (string xref) |
| 0x801a790 | 99 | refs: [AM] Mutex not initialized | inferred (string xref) |
| 0x801a808 | 69 | refs: [AM] Mutex not initialized | inferred (string xref) |
| 0x801a8a4 | 27 | refs: [AM] already initialized | inferred (string xref) |
| 0x801a9a4 | 101 | refs: [AM] Defuse id %d; [AM] id %d not found | inferred (string xref) |
| 0x801aa20 | 143 | refs: [AM] Process id %d at %d (%d) | inferred (string xref) |
| 0x801ab6c | 297 | refs: [b64] %s | inferred (string xref) |
| 0x801ae80 | 21 | refs: [BACKLIGHT] set backlight value to %d | inferred (string xref) |
| 0x801af48 | 63 | refs: [BAT] Use cal; [BAT] Use default cal | inferred (string xref) |
| 0x801b104 | 205 | refs: [BAT] %d mv (%d %%) (MIN %d MAX %d) -> State <%s>; [BAT] Failed to measure ADC | inferred (string xref) |
| 0x801b264 | 49 | refs: [%s] Factory reset; charger	set_param <target%> <hyst%> [mv] | inferred (string xref) |
| 0x801b470 | 131 | refs: [BKP] Dump bkp | inferred (string xref) |
| 0x801bb0c | 235 | refs: [HCI] lp_acl_write: Dropped packet | inferred (string xref) |
| 0x801bc00 | 2108 | refs: [HCI] Conn_hdl: 0x%x%x; [HCI] Reason: 0x%x %s | inferred (string xref) |
| 0x801c9bc | 2225 | refs: l2cap_process_sig: conn rsp success, pcb->scid ==  | inferred (string xref) |
| 0x801d794 | 143 | refs: [RFCOMM] close channel %d | inferred (string xref) |
| 0x801da3c | 287 | refs: [RFCOMM] rfcomm_uih: Buffer full. Dropped packet | inferred (string xref) |
| 0x801db60 | 291 | refs: [RFCOMM] rfcomm_uih_credits: Buffer full. Dropped  | inferred (string xref) |
| 0x801e040 | 1007 | refs: [RFCOMM]  disconnect from %s:RFCOMM_DM; [RFCOMM] disconnect from %s:RFCOMM_UA | inferred (string xref) |
| 0x801efb8 | 163 | refs: [LWBT] No pbuf available, evt lost!; [LWBT] Unhandled type (0x%02x), evt lost! | inferred (string xref) |
| 0x801f0e8 | 73 | refs: [PHY] ERR timeout reset stack | inferred (string xref) |
| 0x801f144 | 5 | refs: bt chip disable unimplemented | inferred (string xref) |
| 0x801f1b8 | 21 | refs: [hci] init module | inferred (string xref) |
| 0x801f2dc | 61 | refs: [LWBT] set lwbt_ble_gap_on_peer_os_identification  | inferred (string xref) |
| 0x801f34c | 91 | refs: [LWBT] INTERNAL_QUEUE_SIZE is too small | inferred (string xref) |
| 0x801f3b4 | 235 | refs: [LWBT] Cannot wait inside lwbt thread; [LWBT] Cannot wait on non-cmd type; [LWBT] INTERNAL_QUEUE_SIZE is too small | inferred (string xref) |
| 0x801f55c | 3133 | refs: [LWBT] (%d) != UP_STATE; [LWBT] ACL TIMEOUT; [LWBT] do id = %d | inferred (string xref) |
| 0x8020434 | 55 | refs: [hci] bt is UP | inferred (string xref) |
| 0x8020ac4 | 441 | refs: [SDP CB] End of sdp service search; [SDP CB] Trying IAP UUID; [SDP CB] Trying default android UUID | inferred (string xref) |
| 0x8020cb8 | 21 | refs: [RFCOMM CB] rfcomm_disconnected: CN = %d | inferred (string xref) |
| 0x8020e8c | 123 | refs: [SMPCB] smp_find_bonding: not found | inferred (string xref) |
| 0x8020f0c | 29 | refs: [SMPCB] smp_pairing_req: %s | inferred (string xref) |
| 0x8020f38 | 153 | refs: [SMPCB] smp_load_bonding: bonding not found; [SMPCB] smp_load_bonding: no db | inferred (string xref) |
| 0x80210f0 | 169 | refs: [DEVICE] get | inferred (string xref) |
| 0x8021380 | 35 | refs: [BT_WPP] Close ok; [BT_WPP] Continue thread; [BT_WPP] Open ok | inferred (string xref) |
| 0x8021408 | 147 | refs: [BT_WPP] Device = %u Techno = %u; [BT_WPP] Link = %u; [BT_WPP] Link down | inferred (string xref) |
| 0x80216ec | 43 | refs: [BT_WPP] skip packet, not ready | inferred (string xref) |
| 0x8021720 | 59 | refs: [BT_UP] %s; [BT_UP] Reset | inferred (string xref) |
| 0x80217dc | 5 | refs: 	up <mode> (0:NORMAL 1:MONITOR 2:PING 3:BLE NONCON; [BT_UP] %d/%d %d; [BT_UP] %s | inferred (string xref) |
| 0x8022d80 | 17 | refs: [ATT] Link security = %u | inferred (string xref) |
| 0x8023078 | 65 | refs: [SMP] the mac is NOT random resovable | inferred (string xref) |
| 0x80230c0 | 1391 | refs: [SMP] operation timeout; [SMP] pairing failed - reason=0x%02x; [SMP] pairing refused | inferred (string xref) |
| 0x80238f8 | 58 | refs: [SMP] not in initial state  !? | inferred (string xref) |
| 0x802396c | 249 | refs: [SMP] smp_ltk_req_ind: return neg reply | inferred (string xref) |
| 0x8023a78 | 47 | refs: [bluetooth_le] Created new random static MAC | inferred (string xref) |
| 0x8023aac | 17 | refs: [BLE] set data size to [%d] | inferred (string xref) |
| 0x8023b1c | 179 | refs: [bluetooth_le] Advertise bdaddr type = %d; [bluetooth_le] Random addr will be %s MAC address:; random resolvable | inferred (string xref) |
| 0x8023be4 | 65 | refs: [BLE] Failed preparing scan resp; [bluetooth_le] No adv state found for reason %hu | inferred (string xref) |
| 0x8023dd0 | 47 | refs: [ble] ** WARNING: BLE start failed! | inferred (string xref) |
| 0x8023e68 | 127 | refs: [BLE][GATT] ble_gatt_save_cccds: save hdl=0x%02x%0; ble_gatt_save_cccds: buffer too small ! | inferred (string xref) |
| 0x8023ef8 | 153 | refs: [BLE][GATT] ble_gatt_restore_cccds: restore hdl=0x; ble_gatt_restore_cccds: buffer not read completely; ble_gatt_restore_cccds: buffer too small ! | inferred (string xref) |
| 0x8024010 | 125 | refs: [BLE][GATT] Unexpected service type %04x | inferred (string xref) |
| 0x802415c | 313 | refs: [BLE][GATT] value handle 0x%04x have cccd handle 0 | inferred (string xref) |
| 0x80244e8 | 507 | refs: [%s] Bluetooth : BLE_GAP_ADV_FLAG_BR_EDR_NOT_SUPPO | inferred (string xref) |
| 0x80246f4 | 187 | refs: add wpp v3 RX/TX char (with CCCD) | inferred (string xref) |
| 0x802488c | 35 | refs: ble_service_wpp_on_read_done !? | inferred (string xref) |
| 0x80248c0 | 517 | refs: [Bluetooth] product mac = %02x:%02x:%02x:%02x:%02x | inferred (string xref) |
| 0x8024ae0 | 996 | refs: [CARDIO] Not enough memory. | inferred (string xref) |
| 0x8025b48 | 37 | refs: "Performs a HR measurement and print data (if trac | inferred (string xref) |
| 0x8025cac | 33 | refs: [%s] Factory reset; [CFS][WARN] Post update erase needed | inferred (string xref) |
| 0x8025d34 | 225 | refs: [CFS][WARN] Init force erase type=%hu | inferred (string xref) |
| 0x8025e20 | 187 | refs: [CFS][WARN] Corrupted el blk=%lu off=%lu (skipping; [EVT] BT_CONNECTED_NEXT_TRY; [EVT] BT_CONNECTED_OK | inferred (string xref) |
| 0x802606c | 133 | refs: [CM] Error getting some users extras | inferred (string xref) |
| 0x8026100 | 49 | refs: [CM] Invalid connection mode, should be either Wif; [CM] Put DbLib flash and RAM failed with error cod | inferred (string xref) |
| 0x8026140 | 197 | refs: [CM] Bluetooth timeout; [CM] End Bluetooth; [CM] Error starting bluetooth | inferred (string xref) |
| 0x80267f0 | 23 | refs: [CM] Do polling | inferred (string xref) |
| 0x8026810 | 46 | refs: [CM] Do update | inferred (string xref) |
| 0x8026ed8 | 93 | refs: [CONS_LOG] Occurence count for type %d overflowed | inferred (string xref) |
| 0x8028290 | 129 | TLS CertificateVerify callback (Ed25519) | confirmed (pseudocode) |
| 0x80285fc | 234 | TLS server-cert verifier (model-CA, no hostname check) | confirmed (pseudocode) |
| 0x8028640 | 11 | TLS verifier installer | confirmed (pseudocode) |
| 0x80287c4 | 127 | AES-CMAC helper | confirmed (pseudocode) |
| 0x8028990 | 149 | refs: [DBLIB] Element duplicate id : %d; [DBLIB] Element size mismatch id : %d | inferred (string xref) |
| 0x8028a34 | 63 | refs: [DBLIB] Element size mismatch id : %d | inferred (string xref) |
| 0x8028df0 | 169 | refs: [DBLIB] Recover OK; [DBLIB] Recover ROM from Bank%d; [DBLIB] Recover error %d | inferred (string xref) |
| 0x8028ef4 | 511 | refs: DbLib_init already done; [INITDBLIB] Bank autre: %d, address: 0x%x, size 0x; [INITDBLIB] Bank courante: %d, address: 0x%x, size | inferred (string xref) |
| 0x80293fc | 83 | refs: [DBLIB][SUBS] %d, %d | inferred (string xref) |
| 0x8029464 | 79 | refs: [DBLIB][DEL] %d %d | inferred (string xref) |
| 0x80294c8 | 131 | refs: [DBLIB][SUBSADD] %d %d | inferred (string xref) |
| 0x8029564 | 79 | refs: [DBLIB][DEL ALL] %d %d | inferred (string xref) |
| 0x80295c8 | 77 | refs: [DBLIB][SUBS S] %d | inferred (string xref) |
| 0x802962c | 75 | refs: [DBLIB][DEL S] %d | inferred (string xref) |
| 0x8029ea8 | 19 | refs: [DBLIB_PORT] Can't open External Flash | inferred (string xref) |
| 0x8029ed0 | 35 | refs: [DBLIB][ERASEBANK] Bank %d | inferred (string xref) |
| 0x8029efc | 55 | refs: [DBLIB_PORT][W] Addr OOR | inferred (string xref) |
| 0x8029f3c | 63 | refs: [DBLIB_PORT][R] Addr OOR : %i %i %i  | inferred (string xref) |
| 0x8029f84 | 137 | refs: [DBLIB] Addr OOR during copy block (remain %i); [DBLIB_PORT][COPYBANKTOBANK]  | inferred (string xref) |
| 0x802a05c | 13 | refs: [DBLIB] Flash usage ROM: %lu USER: %lu | inferred (string xref) |
| 0x802a18c | 525 | refs: dblib commands | inferred (string xref) |
| 0x802a4dc | 61 | refs: [DBG_MASK] Change IE_DEBUG_MASK to %x | inferred (string xref) |
| 0x802a528 | 25 | refs: [EVT] Timeout timer_cb: %s | inferred (string xref) |
| 0x802a568 | 23 | refs: [EVT] Timeout timer stopped | inferred (string xref) |
| 0x802a584 | 51 | refs: [BT] %s | inferred (string xref) |
| 0x802a5e0 | 39 | refs: [EVT] Disconnect and reboot; [EVT] Reboot; [EVT] Timeout timer updated to %ums | inferred (string xref) |
| 0x802aaa0 | 325 | refs: Factory state : %d; [EVT] Retry timeout timer started to %ums; device_setup listen			: start scale setup, waiting | inferred (string xref) |
| 0x802acdc | 41 | refs: [EVT] Failed to unregister timer %p | inferred (string xref) |
| 0x802ad2c | 25 | refs: [EVT] Failed to create timer sem ! | inferred (string xref) |
| 0x802ad50 | 59 | refs: [EVT] next timeout: in %lums; [EVT] next timeout: none | inferred (string xref) |
| 0x802ad94 | 69 | refs: [EVT] Call timer %p cb %p; [EVT] done | inferred (string xref) |
| 0x802ade4 | 45 | refs: [EVT] create timer %p with cb=%p, arg=%p | inferred (string xref) |
| 0x802ae18 | 85 | refs: [EVT] start timer %p for %d ms | inferred (string xref) |
| 0x802ae78 | 27 | refs: [EVT] Callback parameter updated; [EVT] delete timer %p | inferred (string xref) |
| 0x802af14 | 51 | refs: [EVT] post <%s> (id=%d) data=%p | inferred (string xref) |
| 0x802af50 | 143 | refs: [EVT] events already init, only changing callback; [EVT] evt thread failed | inferred (string xref) |
| 0x802b004 | 81 | refs: [factory_state] factory_state=%d | inferred (string xref) |
| 0x802b060 | 33 | refs: Factory state : %d; factory_state get          : return 0 if factory s | inferred (string xref) |
| 0x802b210 | 33 | refs: [FEATURE_TAGS] Nothings stored | inferred (string xref) |
| 0x802b4a4 | 367 | refs: [FEATURE_TAGS] Skip userid %lu no slot left | inferred (string xref) |
| 0x802b624 | 67 | refs: [FLASH CACHE] Post Update | inferred (string xref) |
| 0x802b700 | 217 | refs: [FLASH CACHE] Tried to insert already existing ite | inferred (string xref) |
| 0x802b7e0 | 197 | refs: [FLASH CACHE] Could not read data | inferred (string xref) |
| 0x802b8ac | 135 | refs: [FLASH CACHE] Init ctx type %lu | inferred (string xref) |
| 0x802b94c | 529 | refs: [FLASH_CACHE_TEST] Couldn't alloc DAT; [FLASH_CACHE_TEST] Ctx not initialized; [FLASH_CACHE_TEST] Inserting item 0x%08lx (size =  | inferred (string xref) |
| 0x802bbb8 | 57 | refs: [fmode_set] mode=0x%x | inferred (string xref) |
| 0x802bc34 | 47 | refs: [fmode_get] mode=0x%x; factory_mode; factory_mode=%u | inferred (string xref) |
| 0x802bcec | 21 | refs: [FWBLK] unsupported ext. table ver=%d | inferred (string xref) |
| 0x802bd08 | 241 | refs: [FWBLK] Can't open ext. flash; [FWBLK] can't malloc ext.table; [FWBLK] can't malloc fwblk_t | inferred (string xref) |
| 0x802be18 | 77 | refs: [FWBLK] Error: IE %d size=%d, expected %d; [FWBLK] IE %d not found | inferred (string xref) |
| 0x802c338 | 245 | URL parser; accepts `http`/`https`, sets default port 80/443 | confirmed (disassembly) |
| 0x802c4b4 | 399 | HTTP request-line builder (POST/GET/HEAD ... HTTP/1.1) | confirmed (pseudocode) |
| 0x802c878 | 657 | refs: [JM] Ignore type %u (unknown depth: %u); [JM] Unexpected int size %d | inferred (string xref) |
| 0x802cba0 | 77 | refs: [WPP] ERROR : protocol %u is not supported | inferred (string xref) |
| 0x802cbf4 | 105 | refs: [WPP] wpp_unpack_arg: arg 0x%04X not found; [WPP] wpp_unpack_arg: failed to unpack arg 0x%04X | inferred (string xref) |
| 0x802cc78 | 375 | refs: test variable len string >%.*s< | inferred (string xref) |
| 0x802d190 | 83 | refs: [wlog] log store failed queue full | inferred (string xref) |
| 0x802d2b0 | 101 | refs: [LOC] New locale: %s; [LOC] Wrong locale asked %s | inferred (string xref) |
| 0x802d32c | 75 | refs: [LOC] Stored locale: %s | inferred (string xref) |
| 0x802d614 | 51 | refs: [MAX30009] Invalid data tag: %x. | inferred (string xref) |
| 0x802d874 | 1211 | refs: BIOZ_IDRV_RGE; BIOZ_VDRV_MAG | inferred (string xref) |
| 0x802dda4 | 107 | refs: BIOZ_I_EN; BIOZ_Q_EN | inferred (string xref) |
| 0x802debc | 262 | refs: BIOZ_GAIN | inferred (string xref) |
| 0x802dfe8 | 868 | refs: BIOZ_AHPF; BIOZ_AMP_BW; BIOZ_AMP_RGE | inferred (string xref) |
| 0x802e3b0 | 417 | refs: BIOZ_ADC_OSR; BIOZ_DAC_OSR | inferred (string xref) |
| 0x802e57c | 864 | refs: BIOZ_AHPF; BIOZ_AMP_BW; BIOZ_AMP_RGE | inferred (string xref) |
| 0x802e9e4 | 888 | refs: BIOZ_CMP; BIOZ_HI_THRESH; BIOZ_LO_THRESH | inferred (string xref) |
| 0x802edb4 | 611 | refs: [MAX30009] Error invalid stimulation freq.; [MAX30009] Error, invalid sampling freq; [MAX30009] PLL lock took %d ticks | inferred (string xref) |
| 0x802f0fc | 201 | refs: [MAX30009] Error while measuring Z0; [MAX30009] Getting samples in bia_raw took %ld tic; [MAX30009] Timeout while getting samples in bia_ra | inferred (string xref) |
| 0x802f1d8 | 1002 | refs: [MAX30009] Bia measurement took %ld ticks.; [MAX30009] PLL freq unlock during BIA.; [MAX30009] Timeout in BIA measurement. | inferred (string xref) |
| 0x802fb2c | 1224 | refs: BIOZ_DRV_RESET; [MAX30009] Calib resistance used: %f. | inferred (string xref) |
| 0x803011c | 309 | refs: BIOZ_BG_EN; BIOZ_DC_RESTORE | inferred (string xref) |
| 0x80302c0 | 459 | refs: [MAX30009][BIA] Error, The difference between high; [MAX30009][BIA] High current OK.; [MAX30009][BIA] High current unstable. | inferred (string xref) |
| 0x8030580 | 607 | refs: [MAX30009] Decreasing IPG current to %i; [MAX30009] Decreasing IPG current to %i. Status = ; [MAX30009] Decreasing IPG gain to %i. Z0 = %lX | inferred (string xref) |
| 0x8030d2c | 417 | refs: Letting the max30009 stimulating freely. | inferred (string xref) |
| 0x803104c | 63 | refs: 	For I+ (DRVP): disabled = %04X; EL1 = %04X; EL2A ; 	For I- (DRVN): disabled = %04X; EL4 = %04X; EL3A ; 	For V+ (BIP) : disabled = %04X; EL1 = %04X; EL2A  | inferred (string xref) |
| 0x80310e0 | 1795 | refs: [MAX30009] Starting the sampling with internal clo | inferred (string xref) |
| 0x8031670 | 27 | refs: [PLS] save err | inferred (string xref) |
| 0x8031690 | 75 | refs: [PLS] no free slot ! | inferred (string xref) |
| 0x8031898 | 55 | refs: [PWR] Negative counter on %s. | inferred (string xref) |
| 0x80318d8 | 41 | refs: [PWR] Disable all | inferred (string xref) |
| 0x8031910 | 15 | refs: [PWR] Init | inferred (string xref) |
| 0x8031d48 | 67 | refs: [PB] state = %d | inferred (string xref) |
| 0x8031fcc | 61 | refs: [PB] %s | inferred (string xref) |
| 0x8032080 | 11 | refs: push_button test <timeout (in sec)> [gpio] | inferred (string xref) |
| 0x8032250 | 49 | refs: [RAW] Post Update | inferred (string xref) |
| 0x803232c | 61 | refs: [RAW] Can't perform post update after init; [RAW] Post Update | inferred (string xref) |
| 0x8033340 | 578 | refs: [RAW] CB header type %d, size %d, offset %d; [RAW] Unknown wpp cmd %d | inferred (string xref) |
| 0x8033728 | 27 | refs: 	- dump [all] : dump all reset ctx | inferred (string xref) |
| 0x80342d0 | 167 | refs: reset board to factory settings | inferred (string xref) |
| 0x80344d0 | 135 | refs: -----BEGIN CERTIFICATE REQUEST-----; commit hash=%08lX%s; freq_id=%d, mux=bia_between_legs, mod=%d, phase=%d | inferred (string xref) |
| 0x8035ad8 | 128 | refs: Wrong certificate length; [CRTVFY] Certificate verification failed; [CRTVFY] Public key does not match | inferred (string xref) |
| 0x8035b24 | 13 | refs: erase			: same as erase_all, but preserve these fa; factory_settings; factory_settings	: restore default factory setting | inferred (string xref) |
| 0x8035f80 | 427 | refs: Error, firmware's version not compatible with the ; Error, the debug uart used is not compatible with ; Unable to allocate memory for plugin. | inferred (string xref) |
| 0x80369a4 | 83 | refs: dblib_1; dblib_2 | inferred (string xref) |
| 0x8036a0c | 1342 | refs:  reverify;  verify;  verify_0s | inferred (string xref) |
| 0x80370b8 | 39 | refs: [SPI] device < %s > not requested | inferred (string xref) |
| 0x80371a0 | 263 | refs: [STACKDUMP] not enough heap to save; [STACKDUMP] task info: | inferred (string xref) |
| 0x8037308 | 217 | refs: [STACKDUMP] done; [STACKDUMP] no dump n=%d found in heap; [STACKDUMP] rawdata err %d | inferred (string xref) |
| 0x8037714 | 1750 | refs: [SUDOSCAN] Nobody on the scale; [SUDOSCAN] meas_not_above_wall; measure on going (%d steps of %d ms from %d mV to  | inferred (string xref) |
| 0x8038704 | 43 | refs: [SWDOG] enable swdog #%d, timeo=%dms | inferred (string xref) |
| 0x8038738 | 17 | refs: [SWDOG] disable swdog #%d | inferred (string xref) |
| 0x8038754 | 17 | refs: [SWDOG] id : %d timeout : %u | inferred (string xref) |
| 0x80387a4 | 49 | refs: [TIME] load time delta: %u | inferred (string xref) |
| 0x80387e4 | 139 | refs: [TIME] %u/%u (diff=%d); [TIME] RC %d; [TIME] abs(time_drift) <= 2 (do not save delta) | inferred (string xref) |
| 0x8038ab8 | 35 | refs: Enable/disable debug traces | inferred (string xref) |
| 0x8038b60 | 77 | refs: [UPDATE] Exp size <%d>; [UPDATE] Previous UPDATE_STATS not found (%s); [UPDATE] Too many bytes pushed ! | inferred (string xref) |
| 0x8038c78 | 33 | refs: [UPDATE] Set boot mode: %d | inferred (string xref) |
| 0x8038ca4 | 131 | refs: [UPDATE CHOOSING BLOCK] | inferred (string xref) |
| 0x8038d34 | 139 | refs: [UPDATE] Dl OK, use the new fw; [UPDATE] Dl cancelled; [UPDATE] Dl failed, use the rescue fw | inferred (string xref) |
| 0x8038de0 | 73 | refs: [UPDATE] DbLib fail subsadd UPDATE_STATS | inferred (string xref) |
| 0x8038e34 | 219 | refs: [INIT UPDATE] Downloading firmware at %x ; [UPDATE] Cannot erase; [UPDATE] Cannot malloc pages | inferred (string xref) |
| 0x8038f30 | 57 | refs: [UPDATE] Previous UPDATE_STATS not found (%s) | inferred (string xref) |
| 0x8038fc0 | 107 | refs: [UPDATE] expected %d bytes, received %d bytes; [UPDATE] finish_spi_pusher | inferred (string xref) |
| 0x80390b8 | 109 | refs: [CHUNKED_UPDATE] [CHUNKED_UPDATE] wrong feed | inferred (string xref) |
| 0x8039188 | 37 | refs: [CHUNKED_UPDATE] buf malloc error when verifying; [CHUNKED_UPDATE] chksum error; [CHUNKED_UPDATE] chksum ok | inferred (string xref) |
| 0x803930c | 115 | refs: [CHUNKED_UPDATE] not aligned | inferred (string xref) |
| 0x803943c | 217 | refs: [CHUNKED_UPDATE] calloc error; [CHUNKED_UPDATE] malloc error | inferred (string xref) |
| 0x803968c | 72 | refs: [CHUNKED_UPDATE] %d / %d | inferred (string xref) |
| 0x8039840 | 193 | refs: [WPP] Chunked update different sha1 than current, ; [WPP] Chunked update different sha1 than installed; [WPP] Error calling %s without cu_ctx | inferred (string xref) |
| 0x8039d98 | 165 | refs: bootloader | inferred (string xref) |
| 0x803a064 | 25 | refs: [VAS] Can't get coords for bank %d; [VAS] Post Update | inferred (string xref) |
| 0x803a0e8 | 27 | refs: [VAS] Bank %d fully erased during init; [VAS] Post Update | inferred (string xref) |
| 0x803a2bc | 47 | refs: [VAS] t:%d | inferred (string xref) |
| 0x803a9c4 | 72 | refs: [VASISTAS] Error: unknown vasistas size | inferred (string xref) |
| 0x803aa38 | 244 | refs: [VASISTAS] Error: unknown vasistas payload size | inferred (string xref) |
| 0x803ab58 | 65 | refs: [VASISTAS] ERROR: get size unknown activity=%d | inferred (string xref) |
| 0x803aba4 | 133 | refs: [VAS] Unexpected read size | inferred (string xref) |
| 0x803ac34 | 436 | refs: [VAS] %lu:%u:%u | inferred (string xref) |
| 0x803ae48 | 17 | refs: [wam_screen] Img and mask must have the same size | inferred (string xref) |
| 0x803b98c | 331 | refs: [ST7789XX] No power initialization sequence define | inferred (string xref) |
| 0x803c420 | 473 | refs: [WEATHER] GOOD weather IE; [WEATHER] No weather IE; [WEATHER] t=%u, day=%d, hour=%d | inferred (string xref) |
| 0x803c938 | 737 | refs: Not centered: reset weight; Stable after %lu s | inferred (string xref) |
| 0x803cd34 | 137 | refs: [WEIGHTS] Filter memory error | inferred (string xref) |
| 0x803cdd4 | 870 | refs:     w %3u measure %5u; [WEIGHTS] Calib %u got %u range %d - %d noise %u (; [WEIGHTS] Calib %u seems ok got %u range %u, wait  | inferred (string xref) |
| 0x803d184 | 139 | refs: [WEIGHTS] %s missing calib; [WEIGHTS] Detect %d g; weight_single_detect | inferred (string xref) |
| 0x803d304 | 589 | refs: New tare %u (previous %u); Tare %u (bridge mode %u); Tare value %u range %u | inferred (string xref) |
| 0x803d598 | 251 | refs: [WEIGHTS] ADC request failed; [WEIGHTS] Filter memory error; weight_single_measure | inferred (string xref) |
| 0x803d6c4 | 163 | refs: [WEIGHTS] ADC request failed; weight_single_select | inferred (string xref) |
| 0x803d78c | 123 | refs: weight,left_right,front_rear,volume; weight_single_equilibrium | inferred (string xref) |
| 0x803d934 | 67 | refs: [WEIGHT_SINGLE] Raw temperature %u | inferred (string xref) |
| 0x803d9fc | 135 | refs: [WEIGHT SINGLE] Filter memory error | inferred (string xref) |
| 0x803dab8 | 88 | refs: measure [duration (s)] [with_pos]; weight_single_oscillo [freq (kHz)] [duration (ms)] | inferred (string xref) |
| 0x803db44 | 926 | refs: Measured %d.%.2d; Missing WeightCalParam in DbLib; [RAW] Invalid bridge mode | inferred (string xref) |
| 0x803dfd4 | 505 | refs: [WEIGHT SINGLE] %s; [WEIGHT SINGLE] Sampling frequency out of range [1; [WEIGHTS] Requested %dkHz using %uHz | inferred (string xref) |
| 0x803e52c | 113 | refs: [WFTL] Post Update | inferred (string xref) |
| 0x803e62c | 147 | refs: [WFTL] Type %d not requesting last block + 1 | inferred (string xref) |
| 0x803e748 | 123 | refs: [WFTL] Type %d not erasing first block (%d instead | inferred (string xref) |
| 0x803e884 | 313 | refs: [WFTL] Error : Should have found index %d for type | inferred (string xref) |
| 0x803e9f0 | 815 | refs: [WFTL] Error : already a first block for type %d; [WFTL] Error : already a last block for type %u; [WFTL] Found %d / %d blocks for type %d | inferred (string xref) |
| 0x803ed38 | 534 | refs: [WFTL] Could not request block; [WFTL] Reservation issue | inferred (string xref) |
| 0x803f1ec | 129 | refs: [WFTL] Update : releasing type %d | inferred (string xref) |
| 0x803f4ec | 149 | refs: DBLib error; Default SSID not set in DBLib. Use set_ssid comman | inferred (string xref) |
| 0x803fc1c | 107 | refs: [WIFIM] dhcp_release; [WIFIM] wait for tcp connections to close...; [WIFIM] waited for %d ms | inferred (string xref) |
| 0x803fcac | 47 | refs: [WIFIM] Interface Down (Status : 0x%x); [WIFIM] Interface UP (Status : 0x%x); [WIFIM] scan: bad state %d | inferred (string xref) |
| 0x803fd30 | 271 | refs: [WIFIM] Driver init error %d; [WIFIM] Init; [WIFIM] Init hardware driver | inferred (string xref) |
| 0x803fe7c | 31 | refs: [WIFIM] Request | inferred (string xref) |
| 0x803fea4 | 69 | refs: [WIFIM] Deinit; [WIFIM] Expected to be in WIFIM_STATE_DRV_INITED s | inferred (string xref) |
| 0x803fefc | 73 | refs: [WIFIM] scan: %d APs found, rc=%d | inferred (string xref) |
| 0x803ff58 | 55 | refs: [WIFIM] scan_single: <%.*s> not found | inferred (string xref) |
| 0x803ff98 | 41 | refs: [WIFIM] leave: bad state %d, apsta=%d | inferred (string xref) |
| 0x803ffe4 | 229 | refs: [WIFIM] join: RSSI=%d, BSSID: %02x:%02x:%02x:%02x:; [WIFIM] join: SSID <%.*s> join rc=%d after %d atte; [WIFIM] join: attempt #%d, rc=%d | inferred (string xref) |
| 0x80400ec | 159 | refs: [WIFIM] Try join; [WIFIM] join_by_scan: error; [WIFIM] join_by_scan: success | inferred (string xref) |
| 0x8040198 | 61 | refs: [WIFIM] join_by_ssid: SSID <%.*s> scan rc=%d | inferred (string xref) |
| 0x80401e0 | 73 | refs: [WIFIM] connect: join failed rc=%d; [WIFIM] join failed : try rescan AP; [WIFIM] rescan succeeded, save new params | inferred (string xref) |
| 0x8040238 | 171 | refs: [WIFIM] Compute WPA key; [WIFIM] WPA key already saved; [WIFIM] join_configured_ap | inferred (string xref) |
| 0x8040314 | 69 | refs: [WIFIM] add_beacon_ie: bad state apsta = %d; [WIFIM] ap_start: bad state %d; [WIFIM] ap_start: error %d | inferred (string xref) |
| 0x80403c8 | 309 | refs: [WIFIM] netif_up: DHCP timeout; [WIFIM] netif_up: bad state %d; [WIFIM] netif_up: up | inferred (string xref) |
| 0x8040548 | 29 | refs: [WIFIM] netif_down: bad state %d | inferred (string xref) |
| 0x8040570 | 57 | refs: [WIFIM] Release; [WIFIM] release, but ap/sta still up !; [WIFIM] release, but netif still up ! | inferred (string xref) |
| 0x80405bc | 41 | refs: [WIFIM] connect_by_ssid: success | inferred (string xref) |
| 0x80405ec | 65 | refs: [WIFIM] connect: no IP settings (use DHCP); [WIFIM] connect: use static ip; [WIFIM] connect_cfg_ap: success | inferred (string xref) |
| 0x804063c | 23 | refs: [WIFIM] disconnect: success | inferred (string xref) |
| 0x8040668 | 21 | refs: wifi_chip_disable; wifi_chip_enable | inferred (string xref) |
| 0x80406a0 | 185 | refs: [WIFIMFW] %s; [WIFIMFW] Firmware block %x : CORRUPTED; [WIFIMFW] Firmware block %x : OK  | inferred (string xref) |
| 0x804078c | 35 | refs: [WIFIM] DNS[%d]=%s | inferred (string xref) |
| 0x80407f0 | 65 | refs: [WIFIM] Gw=%s; [WIFIM] IP=%s; [WIFIM] Mask=%s | inferred (string xref) |
| 0x8040844 | 41 | refs: [WPP] partial scan results :  | inferred (string xref) |
| 0x804098c | 51 | refs: [WPP] Start scanning of SSID <%.*s>; [WPP] Start scanning of all SSIDs | inferred (string xref) |
| 0x80409d8 | 43 | refs: [CUSTO_SCREEN] Image too big for type %d - Do not  | inferred (string xref) |
| 0x8040b10 | 131 | refs: [CUSTO_SCREEN] fetch error %d; [custo_screen] Not enough memory | inferred (string xref) |
| 0x8040bcc | 51 | refs: [CUSTO_SCREEN] Failed to INSERT content, error %d; [CUSTO_SCREEN] Failed to INSERT screen, error %d; [CUSTO_SCREEN][WPP] Custo screen data stored succe | inferred (string xref) |
| 0x80410a8 | 275 | refs: [WPP] %s | inferred (string xref) |
| 0x8041230 | 53 | refs: [WPP] %s %d | inferred (string xref) |
| 0x8041270 | 77 | refs: [WPP] %s %d | inferred (string xref) |
| 0x80412c8 | 77 | refs: WPP_CMD_FEATURE_MASK_SET; [WPP] %s received | inferred (string xref) |
| 0x8041320 | 69 | refs: [WPP] %s %s | inferred (string xref) |
| 0x8041370 | 1152 | refs: Sending dblib; WPP_RAW_DATA_READ_ALL; WPP_RAW_DATA_READ_FROM_OLDEST | inferred (string xref) |
| 0x804198c | 161 | refs: WPP_CMD_PROBE; [WPP] %s received | inferred (string xref) |
| 0x8041b88 | 53 | refs: WPP_CMD_FEATURE_MASK_GET | inferred (string xref) |
| 0x8041c8c | 85 | refs: WPP_CMD_DISCONNECT; WPP_CMD_SETUP_OK; [WPP] WPP_CMD_CONNECT_REASON received, connect_rea | inferred (string xref) |
| 0x8041db8 | 21 | refs: [WPP] state : WPP_STATE_DISCONNECTED | inferred (string xref) |
| 0x8041dd8 | 1093 | WPP command switch (stored-measure/user-unit; appname=WBS13 query) | confirmed (pseudocode) |
| 0x8042340 | 217 | WPP BLE packet dispatcher (Process cmd) | confirmed (pseudocode) |
| 0x8042430 | 41 | refs: [WPP] FRAGFsmSendPacket ng, rc = %d | inferred (string xref) |
| 0x8042460 | 25 | refs: [WPP] Fsm Closed | inferred (string xref) |
| 0x8042480 | 207 | refs: [WPP] Fail to create wpp_thread task; [WPP] Fragfsm init failed; [WPP] wpp_thread task created | inferred (string xref) |
| 0x80425a0 | 65 | refs: [WPP] Cleanup | inferred (string xref) |
| 0x80425e8 | 329 | refs: WPP closing; [WPP] FRAGFsmOpen success; [WPP] Fsm error | inferred (string xref) |
| 0x8042784 | 93 | refs: [WPP] %s %d %s | inferred (string xref) |
| 0x80427f0 | 227 | refs: WPP_CMD_WIFI_COUNTRY; WPP_WIFI_COUNTRY_DEL; WPP_WIFI_COUNTRY_GET | inferred (string xref) |
| 0x804297c | 83 | refs: WPP_CMD_WIFI_GET_SETTINGS | inferred (string xref) |
| 0x80429e0 | 79 | refs: WPP_CMD_WIFI_SCAN | inferred (string xref) |
| 0x8042a50 | 687 | refs: Bad request: no WPP_TYPE_WIFI_AP_CONNECT found; WPP_TYPE_ASSOC_TOKEN; WPP_TYPE_IP | inferred (string xref) |
| 0x8042d94 | 241 | refs: Failed to get ws hostname from DbLib; [WPP] %s %s; [WPP] Prove WEB Services | inferred (string xref) |
| 0x8042f20 | 310 | refs: WS start session failed, rc= | inferred (string xref) |
| 0x8043030 | 110 | refs: wifim_wpp_connect failed rc = | inferred (string xref) |
| 0x804309c | 107 | refs: Sending a WPP_CMD_WIFI_CONNECT reply... | inferred (string xref) |
| 0x8043124 | 402 | refs: WPP_CMD_WIFI_SCAN; WPP_TYPE_IFSETTINGS_SET; WPP_TYPE_WIFI_ENABLE | inferred (string xref) |
| 0x8043544 | 267 | refs: [WPP] found measure time=%ld | inferred (string xref) |
| 0x8043668 | 157 | refs: [WPP_SCALE] Fail to alloc user | inferred (string xref) |
| 0x8043ad0 | 207 | refs: [WPP] Append measure metadata; [WPP] Append measure pwv data | inferred (string xref) |
| 0x8043bb4 | 295 | refs: [WPP] Append measure metadata; [WPP] Append measure pwv data; [WPP] Append measure vascular_age data | inferred (string xref) |
| 0x8043cf4 | 273 | refs: [WPP] Append measure hr data | inferred (string xref) |
| 0x8043e20 | 313 | refs: [WPP] Del all measures; [WPP] Sent all hr measures; [WPP] Sent all measures | inferred (string xref) |
| 0x8044038 | 701 | WPP scale-session relay handler | confirmed (pseudocode) |
| 0x8044388 | 347 | refs: [WPP] Cannot unpack scale session; [WPP] ERR JSON_parser_done KO; [WPP] End of session (NULL carac) | inferred (string xref) |
| 0x804453c | 35 | refs: Enable/disable debug wpp_traces | inferred (string xref) |
| 0x804464c | 89 | refs: [WPP] replybuf_append_arg: arg too big (%dB) ! | inferred (string xref) |
| 0x80446b4 | 117 | refs: [WPP] Missing client TLS keys; [WPP] Not enough space in wpp packet; [WPP] challenge_request random = 0x | inferred (string xref) |
| 0x8044a5c | 102 | refs: [ws_events_wpp] Bad state; {"weight":%ld} | inferred (string xref) |
| 0x8044c74 | 43 | refs: [WSLIB] UPDATE FW START | inferred (string xref) |
| 0x8044ca4 | 27 | refs: [WSLIB] UPDATE FW FINISHED | inferred (string xref) |
| 0x8044cc4 | 35 | refs: [WSLIB] Battery level not found | inferred (string xref) |
| 0x8044cec | 81 | refs: [CNLIB] Update date already set | inferred (string xref) |
| 0x8044d44 | 292 | refs: [AM] Full !; [AM] Set id %d at %d | inferred (string xref) |
| 0x8044df0 | 75 | refs: [CNLIB] Update date already set | inferred (string xref) |
| 0x8044e64 | 109 | refs: [WUI] Deadline greater than swdog limit (%u); [WUI] Task high water mark: %ld | inferred (string xref) |
| 0x8045044 | 47 | refs: [WUI] Failed to push event 0x%08x | inferred (string xref) |
| 0x8045284 | 61 | refs: [Z_NG][MAX30009] Unable to start BIA measurement. | inferred (string xref) |
| 0x8045388 | 57 | refs: [Z_NG][MAX30009] Invalid config choice, use defaul; [Z_NG][MAX30009] Preload cfg I=%d, Gain=%d | inferred (string xref) |
| 0x80453d0 | 37 | refs: [Z_NG] Invalid config, use default | inferred (string xref) |
| 0x8045410 | 131 | refs: BIA measurement with the MAX30009 AFE. | inferred (string xref) |
| 0x8045618 | 171 | refs: [WLT] compute 256-bits wpa key; [WLT] key = <%.*s>; [WLT] passphrase[%d] = <%.*s> | inferred (string xref) |
| 0x80459cc | 185 | host getter / URL builder (DBLIB 0xd1 -> ws.withings.net or override) | confirmed (pseudocode) |
| 0x8045b38 | 277 | refs: [WSLIB] Error - URL buffer is too small. Increase ; [WS] Https_client browsing <%s>; [WS] Https_client err <%d> | inferred (string xref) |
| 0x8045cd8 | 99 | refs: [WS] Parsed status, it's not OK: %d | inferred (string xref) |
| 0x8045d4c | 115 | refs:  WSLIB_DBLIB_ERROR;  WSLIB_SESSION_REDIR | inferred (string xref) |
| 0x8045df0 | 233 | refs: [WS] Assoc_v2; action=create&sessionid=%s&sessionidaccount=%s | inferred (string xref) |
| 0x8045ef8 | 345 | refs: [WS] FireEvent; action=fire&sessionid=%s | inferred (string xref) |
| 0x804607c | 67 | refs: [WSLIB] No event stored (time incorrect) | inferred (string xref) |
| 0x80460c8 | 164 | refs: [WS_EVENTS] Event with time : %ld deleted | inferred (string xref) |
| 0x80460f8 | 65 | refs: [USLIB] %d event(s) flushed, %d error; [USLIB] FLUSH STORED EVENT; [WS] PutFlash (size = %u) | inferred (string xref) |
| 0x8046214 | 1219 | refs: "height":%ld,"weight":%ld,; action=store&sessionid=%s&source=%d&type=%d&format | inferred (string xref) |
| 0x8046774 | 137 | refs: [WS] Not enough memory for URL; [WS] Not enought memory for header; maint?action=store&source=%d&type=%d&format=%s | inferred (string xref) |
| 0x8046818 | 117 | refs: [WS] Sending wlog; [WS][WLOG] Done sending wlogs; [WS][WLOG] Error while sending wlogs | inferred (string xref) |
| 0x804699c | 171 | refs: [WS] HTTP err; [WS] Parse status err; [WS] Status error : %d | inferred (string xref) |
| 0x8046ab8 | 43 | refs: &measuregrps=; ,{"meastime":%ld,"measures":[; [USLIB] STORE_MEASURE_STATE_FINISHED | inferred (string xref) |
| 0x80471e8 | 153 | refs: [WS] StoreMeasure | inferred (string xref) |
| 0x8047290 | 153 | refs: [WS] StoreMeasure | inferred (string xref) |
| 0x8047338 | 171 | refs: [WS] GetLastUpdate; action=getlastupdate&objects=devices&sessionid=%s; v2/measure | inferred (string xref) |
| 0x8047400 | 93 | refs: [WS] Probing WS; action=probe | inferred (string xref) |
| 0x804746c | 171 | /once nonce fetch (__WsLib_Once) | confirmed (pseudocode) |
| 0x8047534 | 45 | refs: [WSLIB] Error Max Account reached!! | inferred (string xref) |
| 0x8047568 | 932 | refs: [WS] %d user(s) parsed; [WS] Change IE_SCALE_CONSTANT; [WS] Change IE_TEMP_UNIT | inferred (string xref) |
| 0x8047948 | 101 | refs: [WSLIB] Max User reached!; [WS] Fail to alloc UserStruct for Session | inferred (string xref) |
| 0x80479bc | 131 | refs: [WS] FW checksum set to <%s>; [WS] FW update needed at <%s>; [WS] Time set to <%d> | inferred (string xref) |
| 0x8047ad4 | 225 | refs: [WS] Stop Session <%s>; action=delete&sessionid=%s | inferred (string xref) |
| 0x8047c20 | 373 | /session action=new login request builder (auth, SHA-256 hash, feature_mask) | confirmed (pseudocode) |
| 0x8047e2c | 59 | refs: [WS] fm modif 0x%x\0x%x | inferred (string xref) |
| 0x8047f44 | 185 | refs: [WS] Get SummaryForScale; action=getforscale&sessionid=%s | inferred (string xref) |
| 0x804801c | 236 | refs: [CHUNKED_UPDATE] %d / %d; [CHUNKED_UPDATE] init failed | inferred (string xref) |
| 0x80480bc | 65 | refs: [WS] Dl OK, use the new fw; [WS] Dl failed, reboot to FIRST BOOT | inferred (string xref) |
| 0x8048490 | 401 | refs: short=1&action=getbydeviceid&sessionid=%s; v2/screen | inferred (string xref) |
| 0x8048648 | 259 | refs: DBLIB_IE_CONSUMPTION_LOG_META; IE_MEASURE; [USLIB] Update timestamp for %s | inferred (string xref) |
| 0x80488ac | 1092 | refs: [USLIB]        <%s> (%d) Weight <%d.%.3d> Delta <%; [USLIB]        Max Delta 48h <%d.%.3d>; [USLIB]        NoOne ! | inferred (string xref) |
| 0x8048d44 | 257 | refs: [USLIB] Unflushed Y_N_2elec_x1000=%d, nhs_eda_flag; [USLIB] Unflushed meas dropped too old t=%ld | inferred (string xref) |
| 0x8048e54 | 113 | refs: [USLIB] Sudo cannot resync last_sync=%u now=%u; [USLIB] Sudo erase; [USLIB] Sudo shift by one month | inferred (string xref) |
| 0x8048ed8 | 271 | refs: [USLIB] Set user; [USLIB] Warning no more allocation to prevent memo | inferred (string xref) |
| 0x8048ff4 | 205 | refs: [USLIB] HANDLE USER DELETED | inferred (string xref) |
| 0x8049134 | 35 | refs: [USLIB] TIME CHANGED | inferred (string xref) |
| 0x8049160 | 47 | refs: [USLIB] Checking  : do user change impacts our <%d; [USLIB] Get the number of measures; [USLIB] USER TAB CHANGED | inferred (string xref) |
| 0x8049194 | 252 | refs: [USLIB] HANDLE USER ADDED | inferred (string xref) |
| 0x804923c | 113 | refs: [USLIB] Delete Oldest Measure; [USLIB] Measure with time : %ld deleted | inferred (string xref) |
| 0x80492b8 | 89 | refs: [USLIB] Measure not found; [USLIB] Measure replaced; [USLIB] Remove Measure from time:%d | inferred (string xref) |
| 0x8049320 | 119 | refs: [USLIB] Measure Replaced; [USLIB] Measure stored; [USLIB] No measure stored (no WIFI & no BT config  | inferred (string xref) |
| 0x80493a8 | 233 | refs: [USLIB] Birthdate %4d-%02d-%02d; [USLIB] Today %4d-%02d-%02d; [USLIB] User not found | inferred (string xref) |
| 0x80494a4 | 171 | refs: [USLIB] Today %4d-%02d-%02d; [USLIB] User not found | inferred (string xref) |
| 0x80495a0 | 117 | refs: [USLIB] Failed to find UserFromMeasure (?); [USLIB] UPDT USER FROM MEAS; [USLIB] User <id=%d> structure updated with measur | inferred (string xref) |
| 0x804962c | 191 | refs: [USLIB] %d measure(s) flushed ; [USLIB] FLUSH STORED MEASURE; [USLIB] Meas corrupted NbId=%d, drop it | inferred (string xref) |
| 0x8049710 | 533 | refs: measure_lasttime:; screens:; weight: | inferred (string xref) |
| 0x8049c80 | 272 | refs: New measures !; Recovered LastCnx from DbLib; [CNLIB] %s | inferred (string xref) |
| 0x8049dd0 | 61 | refs: [CNLIB] %s | inferred (string xref) |
| 0x804bc40 | 25 | X.509 chain/signature verifier | confirmed (pseudocode) |
| 0x804c2e0 | 1613 | X.509 certificate parser | confirmed (pseudocode) |
| 0x804d6c8 | 77 | refs: [NSS Key Log] %s %s %s | inferred (string xref) |
| 0x804ddbc | 3688 | refs: EXPORTER_SECRET; TLS 1.3, client CertificateVerify; TLS 1.3, server CertificateVerify | inferred (string xref) |
| 0x8053864 | 111 | refs: sockets[i].select_waiting == 0 | inferred (string xref) |
| 0x8054b24 | 232 | refs: unknown dns_table entry state: | inferred (string xref) |
| 0x805621c | 251 | refs: arp_table[i].q == NULL; arp_table[i].state == ETHARP_STATE_EMPTY | inferred (string xref) |
| 0x80567d8 | 699 | refs: arp_table[arp_idx].state >= ETHARP_STATE_STABLE | inferred (string xref) |
| 0x8057838 | 331 | refs: mem_free: illegal memory: double free; mem_free: illegal memory: non-linked: double free | inferred (string xref) |
| 0x805c9fc | 71 | refs: [FOREST] WARNING : MAX_ITER_TREE reached | inferred (string xref) |
| 0x805e670 | 91 | HTTPS/TLS setup: install verify/sign/client-cert callbacks | confirmed (pseudocode) |
| 0x805e6e8 | 105 | refs: [HTTPS_CLIENT] %s %d | inferred (string xref) |
| 0x805ed3c | 95 | refs: [WSLIB] Feature tags unknown mode | inferred (string xref) |
| 0x805eda0 | 67 | refs: [WSLIB] Feature tags user dropped | inferred (string xref) |
| 0x805ee24 | 167 | refs: action=getbydevice&sessionid=%s | inferred (string xref) |
| 0x805f008 | 55 | refs: [SCALE] Embedded screen %u not implemented; [SCALE] Screen %u not implemented; [SCALE] Source %hu not implemented | inferred (string xref) |
| 0x805f048 | 297 | refs: [WUI] %s %s; [WUI] Unexpected cardio status %d; [WUI] Unexpected imp status %d | inferred (string xref) |
| 0x8062b6c | 187 | refs: [WUI] No data skip PWV screen | inferred (string xref) |
| 0x8062c44 | 383 | refs: [WUI] No data skip VA screen | inferred (string xref) |
| 0x8063eb4 | 190 | refs: [PREGNANCY] No pregnancy data, so skipping total g | inferred (string xref) |
| 0x8064810 | 213 | refs: [RAW][WARNING] unknown type 0x%.4x !! | inferred (string xref) |
| 0x8066694 | 9 | heap alloc (malloc-like) | confirmed (pseudocode) |
| 0x80666a4 | 9 | heap free | confirmed (pseudocode) |
| 0x806b2e8 | 308 | refs: [LPTIM] Error, the requested LPtimer is not suppor; [LPTIM] Warining, trying to use an already used ti | inferred (string xref) |
| 0x806ef98 | 1073 | refs: [CM] 	action: 	%d; [CM] 	cnx_mode:	%d; [CM] 	sync_flags:	%x | inferred (string xref) |
| 0x8070ba8 | 37 | Ed25519 signature verify | confirmed (pseudocode) |
| 0x8070f1a | 310 | TLS client-identity init (factory Ed25519 cert+key from DBLIB) | confirmed (pseudocode) |
| 0x8071194 | 534 | refs: [DBLIB] Erase old/doublon IE id=%d, size=%d; [DBLIB][FEATURE_TAG] CASE #1: new number of user I; [DBLIB][FEATURE_TAG] CASE #2: new number of featur | inferred (string xref) |
| 0x80711c0 | 124 | refs: [DBLIB] Defaultbank old/doublon IE id=%d, size=%d | inferred (string xref) |
| 0x807127e | 33 | DBLIB item getter | confirmed (pseudocode) |
| 0x8071966 | 202 | refs: [HTTPS_CLIENT] %s; [HTTPS_CLIENT] %s %d; [HTTPS_CLIENT] Parser error %s | inferred (string xref) |
| 0x8074c28 | 76 | refs: [WPP]%s | inferred (string xref) |
| 0x8075d14 | 344 | refs: No dblib weather found; action=getforecast&sessionid=%s&short=1&enrich=t&a | inferred (string xref) |
| 0x807a648 | 3 | refs: ADV_DISABLE_EVT; ADV_ENABLE_EVT; Abbiate cura | inferred (string xref) |

## String-identified bootloader functions

| Address | Size (B) | Inferred name / purpose | Confidence |
|---|---|---|---|
| 0x80001f0 | 239 | refs: [FW] AVAILABLE APP SPACE TOO SMALL; [FW] Can't open ext. flash; [FW] Erasing internal flash: %08x/%08x | inferred (string xref) |
| 0x800030c | 51 | refs: [FW] INVALID SIZE; [FW] Same as internal | inferred (string xref) |
| 0x800034c | 177 | refs: [BL] CRC NOK; [BL] CRC OK; [BL] Can't open ext. flash | inferred (string xref) |
| 0x8000430 | 309 | refs: [CRC] FWBLK%d CRC %s; [CRC] Internal vs FWBLK%d; [CRC] Match FWBLK%d: %s | inferred (string xref) |
| 0x8000590 | 271 | refs: [WCO] Can't open ext. flash; [WCO] Erasing internal flash: 0x%08x->0x%08x; [WCO] Flashing | inferred (string xref) |
| 0x8000708 | 39 | refs: Rebooting to mode <%s> | inferred (string xref) |
| 0x8000730 | 287 | refs: !!! INCOMPATIBLE FUS VERSION 0x%08x !!!; [BL] Flashing; [FW] UPDATE BOOT CRC Failed | inferred (string xref) |
| 0x8000940 | 327 | refs: BOOTHELLO; [Withings] Bootloader version : %d | inferred (string xref) |
| 0x8000c9c | 37 | refs: [FLASH] ERROR DETECTED ECCR=0x%08x | inferred (string xref) |
| 0x80018d4 | 196 | refs: FUS version %d.%d.%d; Received shci_evt=%u; SHCI_SUB_EVT_CODE_READY - FUS_FW_RUNNING  | inferred (string xref) |
| 0x80019c8 | 47 | refs: [WPAN] FUS err rsp=0x%x | inferred (string xref) |
| 0x8001aa4 | 47 | refs: [WPAN] App init is required! | inferred (string xref) |
| 0x8001b24 | 83 | refs: [WPAN] Expected FUS to be running but got sta; [WPAN] Fus running state=0x%x rsp=0x%x | inferred (string xref) |
| 0x8001b88 | 55 | refs: [WPAN] Err starting wireless status=0x%x; [WPAN] Start wireless | inferred (string xref) |
| 0x8001bd4 | 75 | refs: [WPAN] Deleting wireless fw; [WPAN] Err deleting wireless fw status=0x%x | inferred (string xref) |
| 0x8001c34 | 77 | refs: [WPAN] Err installing wireless fw status=0x%x; [WPAN] Old wireless fw, cannot install! | inferred (string xref) |
| 0x8002500 | 53 | refs: [CRC] INTERNAL %s CHECKING | inferred (string xref) |
| 0x8002544 | 21 | refs: [FWBLK] unsupported ext. table ver=%d | inferred (string xref) |
| 0x8002560 | 169 | refs: [FWBLK] Can't open ext. flash; [FWBLK] ext. table corrupted (crc computed=0x; error: fwblk_ptr is NULL | inferred (string xref) |
| 0x8003d00 | 3 | refs: DEFAULT_BOOT; FIRST_BOOT; NORMAL_BOOT | inferred (string xref) |

## wifi section (grouped — third-party WLAN firmware)

1,531 functions, 1,530 decompiled. These are Broadcom/Cypress `wlc_*` WLAN chip
routines (see `06-wifi.md`), not Withings/DexaFix logic. They group into the
`wlc` MAC/PHY control plane, the EAPOL/WPA supplicant (`wlc_wpa_sup_*`,
`wlc_bcol_*`), the TCP/UDP/IP offload (`wlc_add_*_hdr`, `wl_tcpkeep_*`), power
offloads (`wlc_wowlpf_*`), and the IOVAR/IOCTL dispatch. The single failed
function is `FUN_000200E0` (VA `0x200E0`, non-contiguous): Ghidra pcode
generation runs away into an out-of-image address (`r0x008477F0`) even at a
400 MiB payload allowance — a pathological control-flow case in the vendor blob,
not a size limit. Per-function detail is in `decompiled/wifi/decompile-index.json`.
