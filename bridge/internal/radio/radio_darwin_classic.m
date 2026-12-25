//go:build darwin && !ios

// IOBluetooth calls its delegates on the run loop of the thread that asked. Gio's app.Main runs that
// of the main thread, so every call is sent to the main queue, and nothing here may block it. All
// state below is touched on the main queue only. No exception may leave a block or a callback.

#import <Foundation/Foundation.h>
#import <IOBluetooth/IOBluetooth.h>

#include "radio_darwin_classic.h"
#include "_cgo_export.h"

static const int dxPowerOn = 1;
static const BluetoothSDPUUID16 dxSerialPort = 0x1101;

static void dxFail(uint64_t session, NSString *message) {
  dxClassicFailed(session, (char *)[message UTF8String]);
}

@interface DXSession : NSObject <IOBluetoothDeviceInquiryDelegate, IOBluetoothRFCOMMChannelDelegate>
@property(nonatomic) uint64_t number;
@property(nonatomic) BOOL closed;
@property(nonatomic) BOOL lookingUp;  // waiting for the Serial Port service
@property(nonatomic) BOOL opening;    // waiting for the channel
@property(nonatomic, strong) IOBluetoothDeviceInquiry *inquiry;
@property(nonatomic, strong) IOBluetoothDevice *device;
@property(nonatomic, strong) IOBluetoothRFCOMMChannel *channel;
// The buffers of the writes that did not complete: writeAsync does not copy.
@property(nonatomic, strong) NSMutableDictionary<NSNumber *, NSMutableData *> *writes;
@property(nonatomic) uintptr_t lastWrite;
@end

@implementation DXSession

- (void)remember:(IOBluetoothDevice *)device heard:(BOOL)heard {
  NSString *address = device.addressString;
  if (address == nil) {
    return;
  }
  NSString *name = device.name ?: @"";
  const char *cName = [name UTF8String];
  dxClassicDevice(self.number, (char *)[address UTF8String], (char *)(cName ? cName : ""), heard,
                  [device isPaired], [device isConnected]);
}

- (void)heard:(IOBluetoothDeviceInquiry *)inquiry device:(IOBluetoothDevice *)device {
  @try {
    // Late callbacks of a stopped inquiry are ignored.
    if (self.closed || inquiry != self.inquiry) {
      return;
    }
    dxClassicHeard(self.number);
    if (device != nil) {
      [self remember:device heard:YES];
    }
  } @catch (NSException *e) {
    dxFail(self.number, [NSString stringWithFormat:@"Classic discovery failed: %@", e.name]);
  }
}

- (void)deviceInquiryStarted:(IOBluetoothDeviceInquiry *)sender {
  [self heard:sender device:nil];
}

- (void)deviceInquiryDeviceFound:(IOBluetoothDeviceInquiry *)sender
                          device:(IOBluetoothDevice *)device {
  [self heard:sender device:device];
}

- (void)deviceInquiryDeviceNameUpdated:(IOBluetoothDeviceInquiry *)sender
                                device:(IOBluetoothDevice *)device
                      devicesRemaining:(uint32_t)devicesRemaining {
  [self heard:sender device:device];
}

- (void)deviceInquiryComplete:(IOBluetoothDeviceInquiry *)sender
                        error:(IOReturn)error
                      aborted:(BOOL)aborted {
  @try {
    if (self.closed || sender != self.inquiry) {
      return;
    }
    dxClassicHeard(self.number);
    dxClassicInquiryDone(self.number, aborted ? 0 : (int)error);
  } @catch (NSException *e) {
    dxFail(self.number, [NSString stringWithFormat:@"Classic discovery failed: %@", e.name]);
  }
}

// Also called by dx_classic_poll: macOS may not call back for services it has cached.
- (void)findService {
  if (self.closed || !self.lookingUp) {
    return;
  }
  for (IOBluetoothSDPServiceRecord *service in self.device.services) {
    if (![service matchesUUID16:dxSerialPort]) {
      continue;
    }
    BluetoothRFCOMMChannelID identifier = 0;
    if ([service getRFCOMMChannelID:&identifier] != kIOReturnSuccess || identifier < 1 ||
        identifier > 30) {
      continue;
    }
    self.lookingUp = NO;
    self.opening = YES;
    IOBluetoothRFCOMMChannel *channel = nil;
    IOReturn result = [self.device openRFCOMMChannelAsync:&channel
                                            withChannelID:identifier
                                                 delegate:self];
    self.channel = channel;
    if (result != kIOReturnSuccess || channel == nil) {
      self.opening = NO;
      dxFail(self.number,
             [NSString stringWithFormat:@"RFCOMM channel could not open (%d)", (int)result]);
      return;
    }
    dxClassicOpening(self.number);
    return;
  }
}

- (void)opened {
  if (self.closed || !self.opening) {
    return;
  }
  self.opening = NO;
  dxClassicOpened(self.number, (int)[self.channel getMTU]);
}

- (void)sdpQueryComplete:(IOBluetoothDevice *)device status:(IOReturn)status {
  @try {
    if (self.closed || !self.lookingUp) {
      return;
    }
    if (status != kIOReturnSuccess) {
      self.lookingUp = NO;
      dxFail(self.number, [NSString stringWithFormat:@"SDP query failed (%d)", (int)status]);
      return;
    }
    [self findService];
  } @catch (NSException *e) {
    dxFail(self.number, [NSString stringWithFormat:@"SDP query failed: %@", e.name]);
  }
}

- (void)rfcommChannelOpenComplete:(IOBluetoothRFCOMMChannel *)rfcommChannel status:(IOReturn)error {
  @try {
    if (self.closed || !self.opening) {
      return;
    }
    if (error != kIOReturnSuccess) {
      self.opening = NO;
      dxFail(self.number, [NSString stringWithFormat:@"RFCOMM open failed (%d)", (int)error]);
      return;
    }
    // The channel may not be assigned yet when the callback comes from within the open call.
    self.channel = rfcommChannel;
    [self opened];
  } @catch (NSException *e) {
    dxFail(self.number, [NSString stringWithFormat:@"RFCOMM open failed: %@", e.name]);
  }
}

// The buffer is IOBluetooth's: Go copies it before this returns.
- (void)rfcommChannelData:(IOBluetoothRFCOMMChannel *)rfcommChannel
                     data:(void *)dataPointer
                   length:(size_t)dataLength {
  @try {
    if (self.closed || dataLength == 0) {
      return;
    }
    if (dataPointer == NULL || dataLength > 0xFFFF) {
      dxFail(self.number, @"Invalid RFCOMM receive buffer");
      return;
    }
    dxClassicData(self.number, dataPointer, (int)dataLength);
  } @catch (NSException *e) {
    dxFail(self.number, [NSString stringWithFormat:@"Receiving from the scale failed: %@", e.name]);
  }
}

- (void)rfcommChannelClosed:(IOBluetoothRFCOMMChannel *)rfcommChannel {
  @try {
    if (!self.closed) {
      dxClassicClosed(self.number);
    }
  } @catch (NSException *e) {
    dxFail(self.number, [NSString stringWithFormat:@"Closing failed: %@", e.name]);
  }
}

- (void)rfcommChannelWriteComplete:(IOBluetoothRFCOMMChannel *)rfcommChannel
                            refcon:(void *)refcon
                            status:(IOReturn)error {
  @try {
    [self.writes removeObjectForKey:@((uintptr_t)refcon)];
    if (!self.closed) {
      dxClassicWritten(self.number, (int)error);
    }
  } @catch (NSException *e) {
    dxFail(self.number, [NSString stringWithFormat:@"Writing failed: %@", e.name]);
  }
}

- (void)close {
  if (self.closed) {
    return;
  }
  self.closed = YES;
  [self.inquiry stop];
  // isOpen may be false while macOS still owns a pending open: close that too.
  [self.channel closeChannel];
}

@end

// The sessions by number. A closed one is kept: IOBluetooth does not retain its delegates, and may
// still call one. It is a small object, and there is one per scan or connect.
static NSMutableDictionary<NSNumber *, DXSession *> *dxSessions(void) {
  static NSMutableDictionary *sessions;
  static dispatch_once_t once;
  dispatch_once(&once, ^{
    sessions = [NSMutableDictionary dictionary];
  });
  return sessions;
}

static DXSession *dxNewSession(uint64_t number) {
  DXSession *session = [[DXSession alloc] init];
  session.number = number;
  session.writes = [NSMutableDictionary dictionary];
  dxSessions()[@(number)] = session;
  return session;
}

// Runs a block on the main queue and reports its exception to the session.
static void dxOnMain(uint64_t number, void (^block)(void)) {
  dispatch_async(dispatch_get_main_queue(), ^{
    @try {
      block();
    } @catch (NSException *e) {
      dxFail(number, [NSString stringWithFormat:@"IOBluetooth failed: %@ %@", e.name, e.reason]);
    }
  });
}

void dx_classic_inquiry(uint64_t number, int seconds) {
  dxOnMain(number, ^{
    DXSession *session = dxNewSession(number);
    IOBluetoothHostController *controller = [IOBluetoothHostController defaultController];
    if (controller == nil || (int)[controller powerState] != dxPowerOn) {
      dxFail(number, @"Turn on Bluetooth in System Settings");
      return;
    }
    for (IOBluetoothDevice *device in [IOBluetoothDevice pairedDevices]) {
      [session remember:device heard:NO];
    }
    IOBluetoothDeviceInquiry *inquiry = [IOBluetoothDeviceInquiry inquiryWithDelegate:session];
    inquiry.inquiryLength = (uint8_t)seconds;
    inquiry.updateNewDeviceNames = YES;
    session.inquiry = inquiry;
    IOReturn result = [inquiry start];
    if (result != kIOReturnSuccess) {
      dxFail(number, [NSString stringWithFormat:@"Classic inquiry could not start (%d). Check that "
                                                @"this program may use Bluetooth.",
                                                (int)result]);
    }
  });
}

void dx_classic_open(uint64_t number, const char *address) {
  // Copied now: the caller frees it when this returns.
  NSString *text = [NSString stringWithUTF8String:address];
  dxOnMain(number, ^{
    DXSession *session = dxNewSession(number);
    session.device = [IOBluetoothDevice deviceWithAddressString:text];
    if (session.device == nil) {
      dxFail(number, @"Scan again before connecting to this scale");
      return;
    }
    session.lookingUp = YES;
    IOReturn result = [session.device performSDPQuery:session];
    if (result != kIOReturnSuccess) {
      session.lookingUp = NO;
      dxFail(number, [NSString stringWithFormat:@"SDP query failed (%d)", (int)result]);
    }
  });
}

void dx_classic_poll(uint64_t number) {
  dxOnMain(number, ^{
    DXSession *session = dxSessions()[@(number)];
    [session findService];
    if (session.opening && [session.channel isOpen]) {
      [session opened];
    }
  });
}

void dx_classic_write(uint64_t number, const void *data, size_t length) {
  // Copied now: the caller's buffer is Go's.
  NSMutableData *buffer = [NSMutableData dataWithBytes:data length:length];
  dxOnMain(number, ^{
    DXSession *session = dxSessions()[@(number)];
    if (session == nil || session.closed || ![session.channel isOpen] || buffer.length > 0xFFFF) {
      dxClassicWritten(number, (int)kIOReturnNotOpen);
      return;
    }
    session.lastWrite += 1;
    uintptr_t key = session.lastWrite;
    session.writes[@(key)] = buffer;
    IOReturn result = [session.channel writeAsync:buffer.mutableBytes
                                           length:(UInt16)buffer.length
                                           refcon:(void *)key];
    if (result != kIOReturnSuccess) {
      [session.writes removeObjectForKey:@(key)];
      dxClassicWritten(number, (int)result);
    }
  });
}

void dx_classic_close(uint64_t number) {
  dxOnMain(number, ^{
    [dxSessions()[@(number)] close];
  });
}
