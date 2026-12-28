#pragma once
#include <stdbool.h>
#include <stdint.h>

enum {
  DXGATTOK,
  DXGATTAbsent,
  DXGATTDenied,
  DXGATTTarget,
  DXGATTFailed,
};

enum {
  DXGATTInfoService = 1,
  DXGATTBatteryService = 2,
  DXGATTWithingsShift = 2,
};

void *dx_gatt_new(uintptr_t token);
void dx_gatt_open(void *session, uint64_t operation, const char *identifier);
void dx_gatt_services(void *session, uint64_t operation, const char *known_withings);
void dx_gatt_discover(void *session, uint64_t operation, uint16_t service, const uint16_t *fields, int count);
void dx_gatt_discover_wpp(void *session, uint64_t operation, const char *service, const char *characteristic);
void dx_gatt_read(void *session, uint64_t operation, uint16_t field);
// Lists every service and characteristic; dx_gatt_layout_text returns the listing, which the caller frees.
void dx_gatt_layout(void *session, uint64_t operation);
char *dx_gatt_layout_text(void *session);
void dx_gatt_cancel(void *session, uint64_t operation);
void dx_gatt_release(void *session);

void dx_gatt_sleep_read(void *session, uint64_t operation, const char *service, const char *characteristic);
