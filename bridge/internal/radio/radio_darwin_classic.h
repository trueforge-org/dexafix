// The IOBluetooth calls of Bluetooth Classic on macOS. Every function returns at once: the work is
// queued on the main queue, which the window's run loop serves, and the answers come back through the
// dxClassic... functions that Go exports. A session is named by a number, never by a pointer.
#ifndef DEXAFIX_CLASSIC_DARWIN_H
#define DEXAFIX_CLASSIC_DARWIN_H

#include <stddef.h>
#include <stdint.h>

void dx_classic_inquiry(uint64_t session, int seconds);
void dx_classic_open(uint64_t session, const char *address);
void dx_classic_poll(uint64_t session);
void dx_classic_write(uint64_t session, const void *data, size_t length);
// Stops the inquiry and closes the channel of a session.
void dx_classic_close(uint64_t session);

#endif
