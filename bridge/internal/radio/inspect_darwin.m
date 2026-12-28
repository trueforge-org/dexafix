//go:build darwin && !ios && cgo

#import <CoreBluetooth/CoreBluetooth.h>
#import <Foundation/Foundation.h>
#import <dispatch/dispatch.h>
#include <limits.h>
#include <string.h>
#include "inspect_darwin.h"
#include "_cgo_export.h"

// This manager owns just one connection request and does not restore state.
// Calls and delegates share a serial queue; callbacks never wait for Go.
static dispatch_queue_t dxGATTQueue(void) {
  static dispatch_queue_t queue;
  static dispatch_once_t once;
  dispatch_once(&once, ^{ queue = dispatch_queue_create("dexafix.gatt-inspection", DISPATCH_QUEUE_SERIAL); });
  return queue;
}

typedef NS_ENUM(int, DXPhase) {
  DXIdle, DXOpening, DXServices, DXCharacteristics, DXWPPCharacteristic, DXReading,
  DXLayoutServices, DXLayoutCharacteristics, DXSleepRead
};

static CBUUID *dxUUID(uint16_t uuid) {
  return [CBUUID UUIDWithString:[NSString stringWithFormat:@"%04X", (unsigned)uuid]];
}

static int dxStatus(NSError *error) {
  if (error == nil) return DXGATTOK;
  if ([error.domain isEqualToString:CBATTErrorDomain]) {
    switch (error.code) {
      case CBATTErrorReadNotPermitted:
      case CBATTErrorInsufficientAuthentication:
      case CBATTErrorInsufficientAuthorization:
      case CBATTErrorInsufficientEncryption:
      case CBATTErrorInsufficientEncryptionKeySize:
        return DXGATTDenied;
      case CBATTErrorRequestNotSupported:
      case CBATTErrorAttributeNotFound:
        return DXGATTAbsent;
    }
  }
  return DXGATTFailed;
}

// The names are BlueZ's, each after a space.
static NSString *dxProperties(CBCharacteristicProperties properties) {
  NSMutableString *names = [NSMutableString string];
  if (properties & CBCharacteristicPropertyBroadcast) [names appendString:@" broadcast"];
  if (properties & CBCharacteristicPropertyRead) [names appendString:@" read"];
  if (properties & CBCharacteristicPropertyWriteWithoutResponse) [names appendString:@" write-without-response"];
  if (properties & CBCharacteristicPropertyWrite) [names appendString:@" write"];
  if (properties & CBCharacteristicPropertyNotify) [names appendString:@" notify"];
  if (properties & CBCharacteristicPropertyIndicate) [names appendString:@" indicate"];
  if (properties & CBCharacteristicPropertyAuthenticatedSignedWrites) [names appendString:@" authenticated-signed-writes"];
  if (properties & CBCharacteristicPropertyExtendedProperties) [names appendString:@" extended-properties"];
  if (properties & CBCharacteristicPropertyNotifyEncryptionRequired) [names appendString:@" encrypt-notify"];
  if (properties & CBCharacteristicPropertyIndicateEncryptionRequired) [names appendString:@" encrypt-indicate"];
  return names;
}

@interface DXGATTSession : NSObject <CBCentralManagerDelegate, CBPeripheralDelegate>
@property(nonatomic) uintptr_t token;
@property(nonatomic) uint64_t operation;
@property(nonatomic) DXPhase phase;
@property(nonatomic) BOOL requested;
@property(nonatomic) BOOL connected;
@property(nonatomic) BOOL closing;
@property(nonatomic, strong) NSUUID *identifier;
@property(nonatomic, strong) CBCentralManager *manager;
@property(nonatomic, strong) CBPeripheral *peer;
@property(nonatomic, strong) CBService *service;
@property(nonatomic, strong) NSArray<CBUUID *> *knownWithings;
@property(nonatomic, strong) CBService *wppService;
@property(nonatomic, strong) CBUUID *wppCharacteristic;
@property(nonatomic, strong) CBCharacteristic *reading;
@property(nonatomic, strong) NSArray<CBService *> *layoutServices;
@property(nonatomic) NSUInteger layoutIndex;
@property(nonatomic, strong) NSMutableString *layout;
- (void)finish:(int)status services:(int)services value:(NSData *)value;
- (void)cancel;
- (void)nextLayoutService;
@end

@implementation DXGATTSession
- (void)finish:(int)status services:(int)services value:(NSData *)value {
  self.phase = DXIdle;
  if (self.closing) return;
  // Copy only values that can pass Go's length checks; overlong is unavailable.
  int length = value.length <= 24 ? (int)value.length : 0;
  dxGATTEvent(self.token, self.operation, false, status, services, 0, (void *)value.bytes, length, length);
}

- (void)disconnected:(int)status {
  self.requested = NO;
  self.connected = NO;
  if (self.closing) {
    dxGATTEvent(self.token, self.operation, true, DXGATTOK, 0, 0, NULL, 0, 0);
  } else if (self.phase != DXIdle) {
    [self finish:status services:0 value:nil];
  }
}

- (void)cancel {
  self.closing = YES;
  if (self.requested) {
    [self.manager cancelPeripheralConnection:self.peer];
  } else {
    dxGATTEvent(self.token, self.operation, true, DXGATTOK, 0, 0, NULL, 0, 0);
  }
}

// Lists the characteristics of one service at a time. No value is read.
- (void)nextLayoutService {
  if (self.layoutIndex >= self.layoutServices.count) {
    [self finish:DXGATTOK services:0 value:nil];
    return;
  }
  CBService *service = self.layoutServices[self.layoutIndex];
  [self.layout appendFormat:@"S %@\n", service.UUID.UUIDString];
  [self.peer discoverCharacteristics:nil forService:service];
}

- (void)centralManagerDidUpdateState:(CBCentralManager *)manager {
  if (self.closing || self.phase == DXIdle) return;
  switch (manager.state) {
    case CBManagerStateUnknown:
    case CBManagerStateResetting:
      return;
    case CBManagerStateUnauthorized:
      [self finish:DXGATTDenied services:0 value:nil];
      return;
    case CBManagerStatePoweredOn:
      break;
    default:
      [self finish:DXGATTFailed services:0 value:nil];
      return;
  }
  if (self.phase != DXOpening || self.requested) return;
  NSArray<CBPeripheral *> *matches = [manager retrievePeripheralsWithIdentifiers:@[self.identifier]];
  if (matches.count != 1 || ![matches.firstObject.identifier isEqual:self.identifier]) {
    [self finish:DXGATTTarget services:0 value:nil];
    return;
  }
  self.peer = matches.firstObject;
  self.requested = YES;
  [manager connectPeripheral:self.peer options:nil];
}

- (void)centralManager:(CBCentralManager *)manager didConnectPeripheral:(CBPeripheral *)peer {
  if (peer != self.peer) return;
  if (self.closing) {
    // A successful connection may already have been queued when we canceled.
    [manager cancelPeripheralConnection:peer];
    return;
  }
  if (self.phase != DXOpening) return;
  self.connected = YES;
  peer.delegate = self;
  [self finish:DXGATTOK services:0 value:nil];
}

- (void)centralManager:(CBCentralManager *)manager didFailToConnectPeripheral:(CBPeripheral *)peer error:(NSError *)error {
  if (peer == self.peer) [self disconnected:manager.state == CBManagerStateUnauthorized ? DXGATTDenied : DXGATTFailed];
}

- (void)centralManager:(CBCentralManager *)manager didDisconnectPeripheral:(CBPeripheral *)peer error:(NSError *)error {
  if (peer == self.peer) [self disconnected:manager.state == CBManagerStateUnauthorized ? DXGATTDenied : DXGATTFailed];
}

- (void)peripheral:(CBPeripheral *)peer didDiscoverServices:(NSError *)error {
  if (peer != self.peer || self.closing) return;
  if (self.phase == DXLayoutServices) {
    if (error != nil) {
      [self finish:dxStatus(error) services:0 value:nil];
      return;
    }
    self.layoutServices = [peer.services copy];
    self.layoutIndex = 0;
    self.phase = DXLayoutCharacteristics;
    [self nextLayoutService];
    return;
  }
  if (self.phase != DXServices) return;
  int mask = 0;
  if (error == nil) {
    for (CBService *service in peer.services) {
      if ([service.UUID isEqual:dxUUID(0x180a)]) mask |= DXGATTInfoService;
      if ([service.UUID isEqual:dxUUID(0x180f)]) mask |= DXGATTBatteryService;
      if (self.knownWithings != nil) {
        NSUInteger index = [self.knownWithings indexOfObject:service.UUID];
        if (index < 29) mask |= 1 << (DXGATTWithingsShift + index);
      }
    }
  }
  [self finish:dxStatus(error) services:mask value:nil];
}

- (void)peripheral:(CBPeripheral *)peer didDiscoverCharacteristicsForService:(CBService *)service error:(NSError *)error {
  if (peer != self.peer || self.closing) return;
  if (self.phase == DXLayoutCharacteristics) {
    if (self.layoutIndex >= self.layoutServices.count || service != self.layoutServices[self.layoutIndex]) return;
    if (error != nil) {
      [self.layout appendString:@"E\n"];
    } else {
      for (CBCharacteristic *field in service.characteristics) {
        [self.layout appendFormat:@"C %@%@\n", field.UUID.UUIDString, dxProperties(field.properties)];
      }
    }
    self.layoutIndex += 1;
    [self nextLayoutService];
  } else if (self.phase == DXCharacteristics && service == self.service) {
    [self finish:dxStatus(error) services:0 value:nil];
  } else if (self.phase == DXWPPCharacteristic && service == self.wppService) {
    if (error != nil) {
      [self finish:dxStatus(error) services:0 value:nil];
      return;
    }
    CBCharacteristic *found = nil;
    for (CBCharacteristic *field in service.characteristics) {
      if (![field.UUID isEqual:self.wppCharacteristic]) continue;
      if (found != nil) {
        [self finish:DXGATTTarget services:0 value:nil];
        return;
      }
      found = field;
    }
    if (found == nil) {
      [self finish:DXGATTAbsent services:0 value:nil];
      return;
    }
    // This accessor reports the local limit for writes with response, the
    // bridge's write mode. It neither writes nor reports the ATT MTU.
    NSUInteger maximum = 0;
    if ((found.properties & CBCharacteristicPropertyWrite) &&
        [peer respondsToSelector:@selector(maximumWriteValueLengthForType:)]) {
      maximum = [peer maximumWriteValueLengthForType:CBCharacteristicWriteWithResponse];
    }
    self.phase = DXIdle;
    dxGATTEvent(self.token, self.operation, false, DXGATTOK, 0, maximum <= INT_MAX ? (int)maximum : 0, NULL, 0, 0);
  }
}

- (void)peripheral:(CBPeripheral *)peer didUpdateValueForCharacteristic:(CBCharacteristic *)field error:(NSError *)error {
  if (peer != self.peer || field != self.reading || self.closing) return;
  if (self.phase == DXSleepRead) {
    self.phase = DXIdle;
    // Pass only the semaphore or service-data header. Never copy the
    // identifier tail or any bonding data to the Go callback.
    NSData *value = error == nil ? field.value : nil;
    NSUInteger n = value.length;
    int prefix = 0;
    if (n == 1 && [field.UUID isEqual:[CBUUID UUIDWithString:@"00000007-0000-5749-5448-494e47530000"]]) prefix = 1;
    if ((n == 9 || n == 11) && [field.UUID isEqual:[CBUUID UUIDWithString:@"00000008-0000-5749-5448-494e47530000"]]) prefix = 5;
    dxGATTEvent(self.token, self.operation, false, dxStatus(error), 0, 0,
                prefix ? (void *)value.bytes : NULL, prefix, n <= 512 ? (int)n : -1);
    return;
  }
  if (self.phase != DXReading) return;
  [self finish:dxStatus(error) services:0 value:error == nil ? field.value : nil];
}
@end

void *dx_gatt_new(uintptr_t token) {
  DXGATTSession *s = [DXGATTSession new];
  s.token = token;
  return (__bridge_retained void *)s;
}

void dx_gatt_open(void *session, uint64_t operation, const char *identifier) {
  DXGATTSession *s = (__bridge DXGATTSession *)session;
  dispatch_sync(dxGATTQueue(), ^{
    s.operation = operation;
    s.identifier = [[NSUUID alloc] initWithUUIDString:[NSString stringWithUTF8String:identifier]];
    if (s.identifier == nil) {
      [s finish:DXGATTTarget services:0 value:nil];
      return;
    }
    s.phase = DXOpening;
    s.manager = [[CBCentralManager alloc] initWithDelegate:s queue:dxGATTQueue()
                                                  options:@{ CBCentralManagerOptionShowPowerAlertKey : @NO }];
  });
}

void dx_gatt_services(void *session, uint64_t operation, const char *known_withings) {
  DXGATTSession *s = (__bridge DXGATTSession *)session;
  dispatch_sync(dxGATTQueue(), ^{
    s.operation = operation;
    if (!s.connected) {
      [s finish:DXGATTFailed services:0 value:nil];
      return;
    }
    s.phase = DXServices;
    NSArray<CBUUID *> *standard = @[dxUUID(0x180a), dxUUID(0x180f)];
    if (known_withings == NULL) {
      [s.peer discoverServices:standard];
      return;
    }
    // Extend only the service filter, never the characteristic discovery or read list.
    NSMutableArray<CBUUID *> *known = [NSMutableArray array];
    for (NSString *uuid in [[NSString stringWithUTF8String:known_withings] componentsSeparatedByString:@","]) {
      [known addObject:[CBUUID UUIDWithString:uuid]];
    }
    s.knownWithings = known;
    [s.peer discoverServices:[standard arrayByAddingObjectsFromArray:known]];
  });
}

void dx_gatt_discover(void *session, uint64_t operation, uint16_t number, const uint16_t *fields, int count) {
  DXGATTSession *s = (__bridge DXGATTSession *)session;
  dispatch_sync(dxGATTQueue(), ^{
    s.operation = operation;
    if (!s.connected) {
      [s finish:DXGATTFailed services:0 value:nil];
      return;
    }
    CBService *selected = nil;
    for (CBService *service in s.peer.services) {
      if (![service.UUID isEqual:dxUUID(number)]) continue;
      if (selected != nil) {
        [s finish:DXGATTTarget services:0 value:nil];
        return;
      }
      selected = service;
    }
    if (selected == nil) {
      [s finish:DXGATTAbsent services:0 value:nil];
      return;
    }
    NSMutableArray<CBUUID *> *uuids = [NSMutableArray arrayWithCapacity:(NSUInteger)count];
    for (int i = 0; i < count; ++i) [uuids addObject:dxUUID(fields[i])];
    s.service = selected;
    s.phase = DXCharacteristics;
    [s.peer discoverCharacteristics:uuids forService:selected];
  });
}

void dx_gatt_discover_wpp(void *session, uint64_t operation, const char *service, const char *characteristic) {
  DXGATTSession *s = (__bridge DXGATTSession *)session;
  dispatch_sync(dxGATTQueue(), ^{
    s.operation = operation;
    if (!s.connected) {
      [s finish:DXGATTFailed services:0 value:nil];
      return;
    }
    CBUUID *uuid = [CBUUID UUIDWithString:[NSString stringWithUTF8String:service]];
    CBService *selected = nil;
    for (CBService *candidate in s.peer.services) {
      if (![candidate.UUID isEqual:uuid]) continue;
      if (selected != nil) {
        [s finish:DXGATTTarget services:0 value:nil];
        return;
      }
      selected = candidate;
    }
    if (selected == nil) {
      [s finish:DXGATTAbsent services:0 value:nil];
      return;
    }
    s.wppService = selected;
    s.wppCharacteristic = [CBUUID UUIDWithString:[NSString stringWithUTF8String:characteristic]];
    s.phase = DXWPPCharacteristic;
    [s.peer discoverCharacteristics:@[s.wppCharacteristic] forService:selected];
  });
}

void dx_gatt_read(void *session, uint64_t operation, uint16_t number) {
  DXGATTSession *s = (__bridge DXGATTSession *)session;
  dispatch_sync(dxGATTQueue(), ^{
    s.operation = operation;
    if (!s.connected) {
      [s finish:DXGATTFailed services:0 value:nil];
      return;
    }
    CBCharacteristic *selected = nil;
    for (CBCharacteristic *field in s.service.characteristics) {
      if (![field.UUID isEqual:dxUUID(number)]) continue;
      if (selected != nil) {
        [s finish:DXGATTTarget services:0 value:nil];
        return;
      }
      selected = field;
    }
    if (!(selected.properties & CBCharacteristicPropertyRead)) {
      [s finish:DXGATTAbsent services:0 value:nil];
      return;
    }
    s.reading = selected;
    s.phase = DXReading;
    [s.peer readValueForCharacteristic:selected];
  });
}

void dx_gatt_layout(void *session, uint64_t operation) {
  DXGATTSession *s = (__bridge DXGATTSession *)session;
  dispatch_sync(dxGATTQueue(), ^{
    s.operation = operation;
    if (!s.connected) {
      [s finish:DXGATTFailed services:0 value:nil];
      return;
    }
    s.layout = [NSMutableString string];
    s.phase = DXLayoutServices;
    [s.peer discoverServices:nil];
  });
}

char *dx_gatt_layout_text(void *session) {
  DXGATTSession *s = (__bridge DXGATTSession *)session;
  __block char *text = NULL;
  dispatch_sync(dxGATTQueue(), ^{ text = strdup(s.layout == nil ? "" : s.layout.UTF8String); });
  return text;
}

void dx_gatt_cancel(void *session, uint64_t operation) {
  DXGATTSession *s = (__bridge DXGATTSession *)session;
  dispatch_sync(dxGATTQueue(), ^{
    s.operation = operation;
    [s cancel];
  });
}

void dx_gatt_release(void *session) {
  DXGATTSession *s = (__bridge_transfer DXGATTSession *)session;
  dispatch_sync(dxGATTQueue(), ^{
    // Never leave an owned request on an active manager, even if the OS did
    // not acknowledge cancellation during the bounded wait.
    if (s.requested) [s.manager cancelPeripheralConnection:s.peer];
    s.peer.delegate = nil;
    s.manager.delegate = nil;
    s.manager = nil;
  });
}

// Read one unambiguous readable field from the just-discovered service.
void dx_gatt_sleep_read(void *session, uint64_t operation, const char *service, const char *characteristic) {
  DXGATTSession *s = (__bridge DXGATTSession *)session;
  dispatch_sync(dxGATTQueue(), ^{
    s.operation = operation;
    if (!s.connected) {
      [s finish:DXGATTFailed services:0 value:nil];
      return;
    }
    CBUUID *svc = [CBUUID UUIDWithString:[NSString stringWithUTF8String:service]];
    CBUUID *uuid = [CBUUID UUIDWithString:[NSString stringWithUTF8String:characteristic]];
    CBCharacteristic *selected = nil;
    for (CBService *candidate in s.layoutServices) {
      if (![candidate.UUID isEqual:svc]) continue;
      for (CBCharacteristic *field in candidate.characteristics) {
        if (![field.UUID isEqual:uuid]) continue;
        if (selected != nil) {
          [s finish:DXGATTTarget services:0 value:nil];
          return;
        }
        selected = field;
      }
    }
    if (!(selected.properties & CBCharacteristicPropertyRead)) {
      [s finish:DXGATTAbsent services:0 value:nil];
      return;
    }
    s.reading = selected;
    s.phase = DXSleepRead;
    [s.peer readValueForCharacteristic:selected];
  });
}
