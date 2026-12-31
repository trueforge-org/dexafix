/*
 * WBS08 (Body Scan) 3201 owner-host extension for DexaFix.
 *
 * Adds WPP command 0x170 (the owner target protocol used by the WBS13 and other YOW
 * scales) to the stock Withings application and makes the in-code cloud host builder use
 * the stored owner host instead of the hard-coded Withings host. It is stateless: all
 * working storage is on the stack, and the reply is passed to the stock WPP callback
 * through the connection's WPP context (base + 0x360), which the stock WPP reply helper
 * clears after the reply is sent.
 *
 * Built as a position-dependent Thumb module linked at 0xcd2f4 (the start of the
 * expansion inserted at the end of the stock application section). See build.sh.
 */
#include <stdint.h>

/* DBLIB item ids and wire magics. Items 0x1f0 and 0x1f1 are not used by the stock image. */
enum {
    OWNER_ITEM = 0x1f0,
    STAGE_ITEM = 0x1f1,
    OWNER_MAGIC = 0x31574f59, /* 'Y','O','W','1' */
    STAGE_MAGIC = 0x31475453, /* 'S','T','G','1' */
    HOST_MAX = 48,
};

/* WPP frame layout on the WBS08. */
enum {
    REPLY_LEN_OFFSET = 0x100,
    REPLY_BUF_SIZE = 0x104,
    WPP_CMD_OWNER = 0x170,
};

/* Stock application function addresses (Thumb entry bit set for C calls). */
typedef int (*db_get_t)(uint32_t id, void *buf, uint32_t len);
typedef int (*db_set_t)(uint32_t id, const void *buf, uint32_t len);
typedef void (*reply_init_t)(void *buf);
typedef int (*wpp_reply_t)(uint32_t base, uint32_t cmd, void *buf, uint32_t flag);
typedef void (*host_build_t)(char *out, uint32_t *flag, uint32_t mode);

#define DB_GET ((db_get_t)0x7fba1u)
#define DB_SET ((db_set_t)0x2ab71u)
#define DB_CREATE ((db_set_t)0x2ab15u)
#define REPLY_INIT ((reply_init_t)0x84d1du)
#define WPP_REPLY ((wpp_reply_t)0x48c55u)
#define STOCK_HOST_BUILD ((host_build_t)0x3596du)

/* WPP connection context passed to the dispatcher is at base + 0x358; its callback
 * pointer is at ctx + 0x190 and its request/response area starts at ctx + 8. */
enum {
    WPP_CTX_OFFSET = 0x358,
    WPP_AREA_OFFSET = 0x360,
    WPP_CALLBACK_OFFSET = 0x190,
};

typedef struct {
    uint32_t magic;
    uint8_t transport;
    uint8_t host_len;
    char host[64];
} owner_record_t;

typedef struct {
    uint32_t magic;
    uint8_t transfer_id;
    uint8_t transport;
    uint8_t total_len;
    uint8_t next_offset;
    char host[64];
} stage_record_t;

/* What the helper leaves at base + 0x360 for the reply callback. All byte-sized fields,
 * so its layout is fixed. */
typedef struct {
    uint8_t operation;
    uint8_t status;
    uint8_t mode;
    uint8_t host_len;
    uint8_t count;
    uint8_t chunk[HOST_MAX];
} owner_reply_state_t;

static void clear_bytes(void *dst, uint32_t len) {
    volatile uint8_t *p = (volatile uint8_t *)dst;
    for (uint32_t i = 0; i < len; i++) p[i] = 0;
}

static int db_save(uint32_t id, const void *buf, uint32_t len) {
    int r = DB_SET(id, buf, len);
    if (r != 0) r = DB_CREATE(id, buf, len);
    return r;
}

/* A host name as DexaFix's bridge sends it: 1..48 lowercase letters, digits, hyphens and
 * dots; each label is non-empty, starts and ends with a letter or digit, and is at most
 * 63 bytes (automatic at 48 total). Dotted IPv4 addresses fit the same rule. */
static int hostname_valid(const char *p, uint32_t len) {
    if (len == 0 || len > HOST_MAX) return 0;
    uint32_t label = 0;
    for (uint32_t i = 0; i < len; i++) {
        uint8_t c = (uint8_t)p[i];
        if (c == '.') {
            if (label == 0 || p[i - 1] == '-') return 0;
            label = 0;
            continue;
        }
        if ((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
            if (label == 0 && c == '-') return 0;
            if (++label > 63) return 0;
            continue;
        }
        return 0;
    }
    return label != 0 && p[len - 1] != '-';
}

static int load_owner(char *host, uint8_t *mode, uint8_t *length) {
    owner_record_t record;
    clear_bytes(&record, sizeof(record));
    if (DB_GET(OWNER_ITEM, &record, sizeof(record)) != 0) return 0;
    if (record.magic != OWNER_MAGIC || record.transport > 1 ||
        !hostname_valid(record.host, record.host_len) ||
        record.host[record.host_len] != 0) return 0;
    for (uint32_t i = 0; i <= record.host_len; i++) host[i] = record.host[i];
    *mode = record.transport;
    *length = record.host_len;
    return 1;
}

static int save_owner(const char *host, uint8_t mode, uint8_t length) {
    if (mode > 1 || !hostname_valid(host, length)) return 1;
    owner_record_t record;
    clear_bytes(&record, sizeof(record));
    record.magic = OWNER_MAGIC;
    record.transport = mode;
    record.host_len = length;
    for (uint32_t i = 0; i < length; i++) record.host[i] = host[i];
    return db_save(OWNER_ITEM, &record, sizeof(record)) == 0 ? 0 : 3;
}

static int commit_owner(const char *source, uint8_t mode, uint8_t length,
                        char *readback, uint8_t *out_mode, uint8_t *out_length) {
    int status = save_owner(source, mode, length);
    if (status != 0) return status;
    return load_owner(readback, out_mode, out_length) ? 0 : 3;
}

/* wbs08_owner_reply is installed as the WPP callback and called by the stock WPP loop
 * with base (the connection object) once it has set the connection state to 3. */
__attribute__((used, noinline)) static void wbs08_owner_reply(uint32_t base) {
    volatile uint8_t *state = (volatile uint8_t *)(uintptr_t)(base + WPP_AREA_OFFSET);
    uint8_t operation = state[0], status = state[1], mode = state[2];
    uint8_t host_len = state[3], count = state[4];
    uint8_t chunk[HOST_MAX];
    for (uint32_t i = 0; i < HOST_MAX; i++) chunk[i] = state[5 + i];
    if (count > HOST_MAX) count = HOST_MAX;

    uint8_t reply[REPLY_BUF_SIZE] __attribute__((aligned(4)));
    REPLY_INIT(reply);
    reply[5] = 1;
    reply[6] = 0x70;
    reply[7] = 0;
    reply[8] = (uint8_t)(5 + count);
    reply[9] = 1;
    reply[10] = operation;
    reply[11] = status;
    reply[12] = mode;
    reply[13] = host_len;
    for (uint32_t i = 0; i < count; i++) reply[14 + i] = chunk[i];
    *(volatile uint16_t *)(reply + REPLY_LEN_OFFSET) = (uint16_t)(14 + count);
    WPP_REPLY(base, WPP_CMD_OWNER, reply, 1);
}

/* wbs08_wpp_handle is called from the patched dispatcher helper call for command 0x170.
 * r0 is the WPP context (base + 0x358), r1 the raw request TLV, r2 its length. It returns
 * 0 (handled), like the stock helper chain. */
__attribute__((used, noinline)) int wbs08_wpp_handle(uint32_t ctx, const uint8_t *payload, uint32_t length) {
    uint32_t base = ctx - WPP_CTX_OFFSET;
    owner_reply_state_t state;
    clear_bytes(&state, sizeof(state));
    state.operation = 0;
    state.status = 1;
    state.mode = 1;

    char host[64];
    uint8_t mode = 1, host_length = 0;
    uint8_t count = 0, slice_offset = 0, operation = 0, status = 1;
    clear_bytes(host, sizeof(host));

    if (length >= 6 && payload[0] == 1 && payload[1] == 0x70 &&
        payload[2] == 0 && (uint32_t)payload[3] + 4 == length && payload[4] == 1) {
        operation = payload[5];
        if (operation == 0 && length == 6) {
            status = load_owner(host, &mode, &host_length) ? 0 : 2;
            if (status == 0) count = host_length;
        } else if (operation == 1 && length >= 8) {
            uint8_t requested_mode = payload[6];
            uint8_t requested_length = payload[7];
            if (requested_mode <= 1 && requested_length <= HOST_MAX &&
                length == (uint32_t)requested_length + 8)
                status = commit_owner((const char *)&payload[8], requested_mode,
                                      requested_length, host, &mode, &host_length);
            if (status == 0) count = host_length;
        } else if (operation == 2 && length == 9) {
            stage_record_t stage;
            clear_bytes(&stage, sizeof(stage));
            stage.magic = STAGE_MAGIC;
            stage.transfer_id = payload[6];
            stage.transport = payload[7];
            stage.total_len = payload[8];
            if (stage.transport <= 1 && stage.total_len > 0 && stage.total_len <= HOST_MAX) {
                status = db_save(STAGE_ITEM, &stage, sizeof(stage)) == 0 ? 0 : 3;
                if (status == 0) mode = stage.transport;
            }
        } else if (operation == 3 && length >= 10) {
            stage_record_t stage;
            clear_bytes(&stage, sizeof(stage));
            uint8_t chunk_len = payload[8];
            if (chunk_len > 0 && chunk_len <= 6 && length == (uint32_t)chunk_len + 9 &&
                DB_GET(STAGE_ITEM, &stage, sizeof(stage)) == 0 &&
                stage.magic == STAGE_MAGIC && stage.transfer_id == payload[6] &&
                stage.total_len > 0 && stage.total_len <= HOST_MAX && stage.transport <= 1 &&
                stage.next_offset == payload[7] &&
                (uint32_t)stage.next_offset + chunk_len <= stage.total_len) {
                for (uint32_t i = 0; i < chunk_len; i++)
                    stage.host[stage.next_offset + i] = (char)payload[9 + i];
                stage.next_offset = (uint8_t)(stage.next_offset + chunk_len);
                status = db_save(STAGE_ITEM, &stage, sizeof(stage)) == 0 ? 0 : 3;
                if (status == 0) mode = stage.transport;
            }
        } else if (operation == 4 && length == 7) {
            stage_record_t stage;
            clear_bytes(&stage, sizeof(stage));
            if (DB_GET(STAGE_ITEM, &stage, sizeof(stage)) == 0 &&
                stage.magic == STAGE_MAGIC && stage.transfer_id == payload[6] &&
                stage.transport <= 1 && stage.total_len > 0 && stage.total_len <= HOST_MAX &&
                stage.next_offset == stage.total_len) {
                status = commit_owner(stage.host, stage.transport, stage.total_len,
                                      host, &mode, &host_length);
                if (status == 0) host_length = 0; /* the protocol asks for zero here */
            }
        } else if (operation == 5 && length == 7) {
            slice_offset = payload[6];
            status = load_owner(host, &mode, &host_length) ? 0 : 2;
            if (status == 0) {
                if (slice_offset >= host_length) {
                    status = 1;
                } else {
                    count = (uint8_t)(host_length - slice_offset);
                    if (count > 6) count = 6;
                }
            }
        }
    }

    state.operation = operation;
    state.status = status;
    state.mode = mode;
    state.host_len = host_length;
    state.count = count;
    for (uint32_t i = 0; i < count; i++) state.chunk[i] = (uint8_t)host[slice_offset + i];

    volatile uint8_t *dst = (volatile uint8_t *)(uintptr_t)(base + WPP_AREA_OFFSET);
    const uint8_t *src = (const uint8_t *)&state;
    for (uint32_t i = 0; i < sizeof(state); i++) dst[i] = src[i];

    uint32_t callback = ((uint32_t)(uintptr_t)&wbs08_owner_reply) | 1u;
    *(volatile uint32_t *)(uintptr_t)(ctx + WPP_CALLBACK_OFFSET) = callback;
    return 0;
}

/* wbs08_owner_transport returns the stored owner transport (0 http, 1 https) or 2 when no
 * valid owner host is stored. Called by the URL scheme hook. */
__attribute__((used, noinline)) int wbs08_owner_transport(void) {
    char host[64];
    uint8_t mode = 1, length = 0;
    if (!load_owner(host, &mode, &length)) return 2;
    return mode;
}

/* wbs08_host_build replaces the call to the stock host builder at 0x4d29c. */
__attribute__((used, noinline)) void wbs08_host_build(char *out, uint32_t *flag, uint32_t mode) {
    char host[64];
    uint8_t transport = 1, length = 0;
    if (mode == 1 && load_owner(host, &transport, &length)) {
        for (uint32_t i = 0; i <= length; i++) out[i] = host[i];
        out[0x37] = 0;
        out[0x3f] = 0;
        if (flag != 0) *flag = 0;
        return;
    }
    STOCK_HOST_BUILD(out, flag, mode);
}

/* wbs08_restricted_continue lets command 0x170 reach the helper chain in the restricted
 * WPP state, as command 0x155 already does. Returns 0 when the command is allowed. */
__attribute__((used, noinline)) uint32_t wbs08_restricted_continue(uint32_t cmd) {
    return (cmd == 0x155u || cmd == 0x170u) ? 0u : 1u;
}
