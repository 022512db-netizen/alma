// SimTool: a booted iOS Simulator's screen out, a finger and keyboard in,
// without Simulator.app and without a display (the Mac can be asleep).
//
//   SimTool serve <udid> [maxEdge] [quality] [maxFps]
//
// stdout, one record per change of the screen and per event:
//   u32 big-endian length of what follows, u8 kind, then
//   kind 1 (frame): u16 width, u16 height, JPEG bytes
//   kind 2 (event): UTF-8 JSON, {"type":"ready"|"waiting"|"gone"|"error", ...}
// stdin, one JSON object per line:
//   {"t":"touch","phase":"down"|"move"|"up","x":0..1,"y":0..1[,"x2":0..1,"y2":0..1]}
//     x2/y2 put a second finger down, for a pinch or a two-finger rotate
//   {"t":"button","name":"home"|"lock"|"side"|"siri"|"volumeUp"|"volumeDown","phase":"down"|"up"|"press"}
//   {"t":"key","usage":<HID page 7 usage>,"phase":"down"|"up"|"press","mods":[usage...]}
//   {"t":"orientation","value":1..4}   portrait, upside down, landscape left, landscape right
//   {"t":"frame"}   send the current screen again
// The process ends when stdin closes or the device stops being booted.
//
// Everything goes through Xcode's private CoreSimulator and SimulatorKit
// frameworks, loaded at run time: the framebuffer is an IOSurface the
// simulator renders into, and input is Indigo HID messages, the same ones
// Simulator.app sends for its mouse and keyboard. Rotation is a GSEvent to
// SpringBoard's PurpleWorkspacePort; the framebuffer stays portrait, so the
// picture is turned here and touches are turned back.

#import <AppKit/AppKit.h>
#import <CoreImage/CoreImage.h>
#import <Foundation/Foundation.h>
#import <IOSurface/IOSurface.h>
#import <ImageIO/ImageIO.h>
#import <dlfcn.h>
#import <mach/mach.h>
#import <objc/message.h>
#import <unistd.h>

typedef void *(*MouseFn)(CGPoint *, CGPoint *, uint32_t, NSEventType, CGSize, uint32_t);
typedef void *(*ButtonFn)(uint32_t, uint32_t, uint32_t);
typedef void *(*KeyFn)(uint32_t, uint32_t);
typedef void *(*HIDFn)(uint32_t, uint32_t, uint32_t, uint32_t);

static MouseFn mouseMsg;
static ButtonFn buttonMsg;
static KeyFn keyMsg;
static HIDFn hidMsg;
static id device;
static id hid;
static dispatch_queue_t outQueue;
static dispatch_queue_t inputQueue;

// ---- output ----

static void writeAll(const void *buf, size_t len) {
    const uint8_t *p = buf;
    while (len > 0) {
        ssize_t n = write(STDOUT_FILENO, p, len);
        if (n <= 0) {
            if (n < 0 && errno == EINTR) continue;
            exit(0); // the reader went away
        }
        p += n;
        len -= (size_t)n;
    }
}

static void writeRecord(uint8_t kind, NSData *head, NSData *body) {
    uint32_t len = htonl((uint32_t)(1 + head.length + body.length));
    writeAll(&len, 4);
    writeAll(&kind, 1);
    if (head.length) writeAll(head.bytes, head.length);
    if (body.length) writeAll(body.bytes, body.length);
}

static void emit(NSDictionary *event) {
    NSData *json = [NSJSONSerialization dataWithJSONObject:event options:0 error:nil];
    dispatch_async(outQueue, ^{ writeRecord(2, nil, json); });
}

// ---- device ----

// Xcode 27 keeps SimulatorKit with the shared frameworks; Xcode 26 and
// earlier keep it in the developer directory's private frameworks.
static NSString *simulatorKit(NSString *developer) {
    for (NSString *rel in @[ @"../SharedFrameworks/SimulatorKit.framework/SimulatorKit", @"Library/PrivateFrameworks/SimulatorKit.framework/SimulatorKit" ]) {
        NSString *path = [developer stringByAppendingPathComponent:rel].stringByStandardizingPath;
        if ([NSFileManager.defaultManager fileExistsAtPath:path]) return path;
    }
    return nil;
}

static NSString *selectedDeveloperDir(void) {
    NSTask *task = [NSTask new];
    task.launchPath = @"/usr/bin/xcode-select";
    task.arguments = @[ @"-p" ];
    NSPipe *pipe = [NSPipe pipe];
    task.standardOutput = pipe;
    task.standardError = [NSFileHandle fileHandleWithNullDevice];
    @try {
        [task launch];
        [task waitUntilExit];
    } @catch (NSException *e) {
        return nil;
    }
    return [[[NSString alloc] initWithData:[pipe.fileHandleForReading readDataToEndOfFile] encoding:NSUTF8StringEncoding]
        stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceAndNewlineCharacterSet];
}

/// The first Xcode that has simulators: DEVELOPER_DIR, the selected one, then
/// the usual place. The Command Line Tools have none.
static NSString *developerDir(void) {
    NSMutableArray *candidates = [NSMutableArray array];
    NSString *env = NSProcessInfo.processInfo.environment[@"DEVELOPER_DIR"];
    if (env.length) [candidates addObject:env];
    NSString *selected = selectedDeveloperDir();
    if (selected.length) [candidates addObject:selected];
    [candidates addObject:@"/Applications/Xcode.app/Contents/Developer"];
    for (NSString *dir in candidates)
        if (simulatorKit(dir)) return dir;
    return nil;
}

static id findDevice(NSString *developer, NSString *udid, NSString **problem) {
    id ctx = ((id(*)(id, SEL, id, NSError **))objc_msgSend)(objc_getClass("SimServiceContext"), NSSelectorFromString(@"sharedServiceContextForDeveloperDir:error:"), developer, nil);
    id set = ctx ? ((id(*)(id, SEL, NSError **))objc_msgSend)(ctx, NSSelectorFromString(@"defaultDeviceSetWithError:"), nil) : nil;
    if (!set) {
        *problem = @"CoreSimulator did not start";
        return nil;
    }
    for (id d in [set valueForKey:@"devices"]) {
        if ([[[d valueForKey:@"UDID"] UUIDString] caseInsensitiveCompare:udid] == NSOrderedSame) return d;
    }
    *problem = @"No simulator with that UDID";
    return nil;
}

static BOOL booted(void) { return [[device valueForKey:@"stateString"] isEqual:@"Booted"]; }

/// The main screen's port: of the device's display ports, the one with a framebuffer.
static id mainScreen(void) {
    id io = [device valueForKey:@"io"];
    for (id port in [io valueForKey:@"ioPorts"]) {
        if (![port respondsToSelector:@selector(descriptor)]) continue;
        id desc = [port performSelector:@selector(descriptor)];
        if ([desc respondsToSelector:@selector(framebufferSurface)] && [desc performSelector:@selector(framebufferSurface)]) return desc;
    }
    return nil;
}

// ---- orientation ----

// UIDeviceOrientation: 1 portrait, 2 upside down, 3 landscape left (turned
// counterclockwise), 4 landscape right. The picture is the framebuffer
// turned the same way, in quarter turns counterclockwise.
static int orientation = 1;
static int quarterTurns(void) {
    switch (orientation) {
    case 2: return 2;
    case 3: return 1;
    case 4: return 3;
    default: return 0;
    }
}

/// A point on the turned picture, 0…1 from the top left, on the framebuffer.
static CGPoint unturn(double u, double v) {
    switch (quarterTurns()) {
    case 1: return CGPointMake(1 - v, u);
    case 2: return CGPointMake(1 - u, 1 - v);
    case 3: return CGPointMake(v, 1 - u);
    default: return CGPointMake(u, v);
    }
}

// The wire format idb documents for Simulator.app's sendPurpleEvent:.
static BOOL sendOrientation(int value) {
    mach_port_t port = ((mach_port_t(*)(id, SEL, id, NSError **))objc_msgSend)(device, NSSelectorFromString(@"lookup:error:"), @"PurpleWorkspacePort", nil);
    if (!port) return NO;
    uint8_t buf[112] = {0};
    mach_msg_header_t *header = (mach_msg_header_t *)buf;
    header->msgh_bits = MACH_MSGH_BITS(MACH_MSG_TYPE_COPY_SEND, 0);
    header->msgh_size = 108;
    header->msgh_remote_port = port;
    header->msgh_id = 0x7B;
    uint32_t type = 50 | 0x20000, size = 4, payload = (uint32_t)value; // GSEventTypeDeviceOrientationChanged | host flag
    memcpy(buf + 0x18, &type, 4);
    memcpy(buf + 0x48, &size, 4);
    memcpy(buf + 0x4C, &payload, 4);
    return mach_msg(header, MACH_SEND_MSG | MACH_SEND_TIMEOUT, header->msgh_size, 0, MACH_PORT_NULL, 2000, MACH_PORT_NULL) == KERN_SUCCESS;
}

// ---- input ----

static void sendMsg(void *msg) {
    if (!msg || !hid) return;
    dispatch_semaphore_t sem = dispatch_semaphore_create(0);
    ((void (*)(id, SEL, void *, BOOL, id, id))objc_msgSend)(hid, NSSelectorFromString(@"sendWithMessage:freeWhenDone:completionQueue:completion:"), msg, YES,
                                                         dispatch_get_global_queue(0, 0), ^(NSError *e) {
                                                             if (e) emit(@{ @"type" : @"error", @"message" : e.localizedDescription ?: @"input failed" });
                                                             dispatch_semaphore_signal(sem);
                                                         });
    dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, 2 * NSEC_PER_SEC));
}

static double clamp01(id v) {
    double d = [v isKindOfClass:NSNumber.class] ? [v doubleValue] : 0;
    return d < 0 ? 0 : d > 1 ? 1 : d;
}

// A drag is a run of mouse-downs at new places: Indigo has no "dragged"
// that the simulator follows to the end (LeftMouseDragged left swipes stuck).
// A down and an up that arrive together (a quick tap over a slow link) are
// no tap to iOS at all: the finger stays down at least this long.
static const double MIN_TOUCH_SECONDS = 0.04;
static CFAbsoluteTime touchDownAt = 0;

static void touch(double x, double y, NSDictionary *second, NSString *phase) {
    CGPoint p = unturn(x, y);
    CGPoint p2 = second ? unturn(clamp01(second[@"x2"]), clamp01(second[@"y2"])) : CGPointZero;
    BOOL up = [phase isEqual:@"up"];
    if (up) {
        double held = CFAbsoluteTimeGetCurrent() - touchDownAt;
        if (held < MIN_TOUCH_SECONDS) usleep((useconds_t)((MIN_TOUCH_SECONDS - held) * 1e6));
    } else if ([phase isEqual:@"down"]) {
        touchDownAt = CFAbsoluteTimeGetCurrent();
    }
    sendMsg(mouseMsg(&p, second ? &p2 : NULL, 0x32, up ? NSEventTypeLeftMouseUp : NSEventTypeLeftMouseDown, CGSizeMake(1, 1), 0));
}

static uint32_t buttonSource(NSString *name) {
    if ([name isEqual:@"lock"]) return 0x1;
    if ([name isEqual:@"side"]) return 0xbb8;
    if ([name isEqual:@"siri"]) return 0x400002;
    return 0x0; // home
}

// The volume buttons are consumer-page usages on the keyboard's target (0x64).
// Target 0 restarts SpringBoard.
static uint32_t volumeUsage(NSString *name) {
    if ([name isEqual:@"volumeUp"]) return 0xe9;
    if ([name isEqual:@"volumeDown"]) return 0xea;
    return 0;
}

static void button(NSString *name, NSString *phase) {
    uint32_t volume = volumeUsage(name);
    if (volume) {
        if (!hidMsg) return;
        if (![phase isEqual:@"up"]) sendMsg(hidMsg(0x64, 0x0c, volume, 1));
        if ([phase isEqual:@"press"]) usleep(80000);
        if (![phase isEqual:@"down"]) sendMsg(hidMsg(0x64, 0x0c, volume, 2));
        return;
    }
    uint32_t source = buttonSource(name);
    if (![phase isEqual:@"up"]) sendMsg(buttonMsg(source, 1, 0x33));
    if ([phase isEqual:@"press"]) usleep(80000);
    if (![phase isEqual:@"down"]) sendMsg(buttonMsg(source, 2, 0x33));
}

static void key(uint32_t usage, NSString *phase, NSArray *mods) {
    BOOL press = [phase isEqual:@"press"];
    if (press)
        for (NSNumber *m in mods) sendMsg(keyMsg(m.unsignedIntValue, 1));
    if (![phase isEqual:@"up"]) sendMsg(keyMsg(usage, 1));
    if (![phase isEqual:@"down"]) sendMsg(keyMsg(usage, 2));
    if (press)
        for (NSNumber *m in mods.reverseObjectEnumerator) sendMsg(keyMsg(m.unsignedIntValue, 2));
}

// ---- screen ----

static double maxEdge = 1400;
static double quality = 0.7;
static double minInterval = 1.0 / 60;
static BOOL encoding = NO;
static BOOL dirty = NO;
static CFAbsoluteTime lastFrameAt = 0;
static int lastW = 0, lastH = 0;
static CIContext *ci;
static CGColorSpaceRef srgb;
static dispatch_queue_t encodeQueue;
static id screen;
static NSUUID *callbackId;

static void encodeFrame(void);

// Called on encodeQueue. A change while a frame is being made is never
// dropped, only folded into the next one, so the last picture is current.
static void requestFrame(void) {
    if (encoding) {
        dirty = YES;
        return;
    }
    encoding = YES;
    double wait = minInterval - (CFAbsoluteTimeGetCurrent() - lastFrameAt);
    if (wait > 0) dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(wait * NSEC_PER_SEC)), encodeQueue, ^{ encodeFrame(); });
    else encodeFrame();
}

static void encodeFrame(void) {
    @autoreleasepool {
        dirty = NO;
        IOSurfaceRef surface = (__bridge IOSurfaceRef)[screen performSelector:@selector(framebufferSurface)];
        if (surface) {
            CIImage *img = [CIImage imageWithIOSurface:surface];
            int turns = quarterTurns();
            if (turns) {
                img = [img imageByApplyingTransform:CGAffineTransformMakeRotation(turns * M_PI_2)];
                img = [img imageByApplyingTransform:CGAffineTransformMakeTranslation(-img.extent.origin.x, -img.extent.origin.y)];
            }
            CGSize size = img.extent.size;
            double scale = MIN(1.0, maxEdge / MAX(size.width, size.height));
            if (scale < 1) img = [img imageByApplyingTransform:CGAffineTransformMakeScale(scale, scale)];
            NSData *jpg = [ci JPEGRepresentationOfImage:img colorSpace:srgb options:@{(id)kCGImageDestinationLossyCompressionQuality : @(quality)}];
            int w = (int)lround(img.extent.size.width), h = (int)lround(img.extent.size.height);
            if (jpg) {
                if (w != lastW || h != lastH) {
                    lastW = w;
                    lastH = h;
                    emit(@{ @"type" : @"size", @"width" : @(w), @"height" : @(h), @"pixelWidth" : @(size.width), @"pixelHeight" : @(size.height) });
                }
                uint16_t head[2] = {htons((uint16_t)w), htons((uint16_t)h)};
                NSData *headData = [NSData dataWithBytes:head length:4];
                dispatch_sync(outQueue, ^{ writeRecord(1, headData, jpg); });
            }
        }
        lastFrameAt = CFAbsoluteTimeGetCurrent();
        encoding = NO;
        if (dirty) requestFrame();
    }
}

static BOOL attachScreen(void) {
    // Ports are proxies, a fresh object per lookup: keep the one that still has a picture.
    if (screen && [screen performSelector:@selector(framebufferSurface)]) return YES;
    id found = mainScreen();
    if (!found) return NO;
    if (screen && callbackId) {
        SEL unregister = NSSelectorFromString(@"unregisterScreenCallbacksWithUUID:");
        if ([screen respondsToSelector:unregister]) ((void (*)(id, SEL, id))objc_msgSend)(screen, unregister, callbackId);
    }
    screen = found;
    callbackId = [NSUUID UUID];
    ((void (*)(id, SEL, id, id))objc_msgSend)(screen, NSSelectorFromString(@"registerCallbackWithUUID:damageRectanglesCallback:"), callbackId, ^(id rects) {
        dispatch_async(encodeQueue, ^{ requestFrame(); });
    });
    dispatch_async(encodeQueue, ^{ requestFrame(); });
    return YES;
}

// ---- main ----

static void handleLine(NSData *line) {
    NSDictionary *msg = [NSJSONSerialization JSONObjectWithData:line options:0 error:nil];
    if (![msg isKindOfClass:NSDictionary.class]) return;
    NSString *t = msg[@"t"];
    NSString *phase = [msg[@"phase"] isKindOfClass:NSString.class] ? msg[@"phase"] : @"press";
    if ([t isEqual:@"frame"]) {
        dispatch_async(encodeQueue, ^{ requestFrame(); });
        return;
    }
    if ([t isEqual:@"orientation"]) {
        int value = [msg[@"value"] isKindOfClass:NSNumber.class] ? [msg[@"value"] intValue] : 1;
        if (value < 1 || value > 4) return;
        dispatch_async(inputQueue, ^{
            if (!sendOrientation(value)) emit(@{ @"type" : @"error", @"message" : @"The simulator did not take the rotation" });
            // The picture turns with the next frame, which the rotation itself damages.
            dispatch_async(encodeQueue, ^{
                orientation = value;
                requestFrame();
            });
        });
        return;
    }
    dispatch_async(inputQueue, ^{
        if ([t isEqual:@"touch"]) touch(clamp01(msg[@"x"]), clamp01(msg[@"y"]), [msg[@"x2"] isKindOfClass:NSNumber.class] ? msg : nil, phase);
        else if ([t isEqual:@"button"]) button([msg[@"name"] isKindOfClass:NSString.class] ? msg[@"name"] : @"home", phase);
        else if ([t isEqual:@"key"] && [msg[@"usage"] isKindOfClass:NSNumber.class]) key([msg[@"usage"] unsignedIntValue], phase, [msg[@"mods"] isKindOfClass:NSArray.class] ? msg[@"mods"] : @[]);
    });
}

static void readInput(void) {
    [NSThread detachNewThreadWithBlock:^{
        NSMutableData *buf = [NSMutableData data];
        uint8_t chunk[4096];
        for (;;) {
            ssize_t n = read(STDIN_FILENO, chunk, sizeof chunk);
            if (n < 0 && errno == EINTR) continue;
            if (n <= 0) exit(0);
            [buf appendBytes:chunk length:(NSUInteger)n];
            for (;;) {
                NSRange nl = [buf rangeOfData:[NSData dataWithBytes:"\n" length:1] options:0 range:NSMakeRange(0, buf.length)];
                if (nl.location == NSNotFound) break;
                @autoreleasepool {
                    handleLine([buf subdataWithRange:NSMakeRange(0, nl.location)]);
                }
                [buf replaceBytesInRange:NSMakeRange(0, nl.location + 1) withBytes:NULL length:0];
            }
        }
    }];
}

static void fail(NSString *message, int code) {
    emit(@{ @"type" : @"error", @"message" : message });
    dispatch_sync(outQueue, ^{});
    exit(code);
}

int main(int argc, char **argv) {
    @autoreleasepool {
        signal(SIGPIPE, SIG_IGN);
        outQueue = dispatch_queue_create("simtool.out", DISPATCH_QUEUE_SERIAL);
        inputQueue = dispatch_queue_create("simtool.input", DISPATCH_QUEUE_SERIAL);
        encodeQueue = dispatch_queue_create("simtool.encode", DISPATCH_QUEUE_SERIAL);
        if (argc < 3 || strcmp(argv[1], "serve") != 0) {
            fprintf(stderr, "usage: SimTool serve <udid> [maxEdge] [quality] [maxFps]\n");
            return 64;
        }
        if (argc > 3 && atof(argv[3]) > 0) maxEdge = atof(argv[3]);
        if (argc > 4 && atof(argv[4]) > 0) quality = MIN(1.0, atof(argv[4]));
        if (argc > 5 && atof(argv[5]) > 0) minInterval = 1.0 / atof(argv[5]);

        NSString *developer = developerDir();
        if (!developer) fail(@"No Xcode with simulators: install Xcode", 2);
        if (!dlopen("/Library/Developer/PrivateFrameworks/CoreSimulator.framework/CoreSimulator", RTLD_NOW)) fail(@"CoreSimulator is not installed: install Xcode", 2);
        void *kit = dlopen(simulatorKit(developer).fileSystemRepresentation, RTLD_NOW);
        if (!kit) fail(@"SimulatorKit not found: install Xcode", 2);
        mouseMsg = (MouseFn)dlsym(kit, "IndigoHIDMessageForMouseNSEvent");
        buttonMsg = (ButtonFn)dlsym(kit, "IndigoHIDMessageForButton");
        keyMsg = (KeyFn)dlsym(kit, "IndigoHIDMessageForKeyboardArbitrary");
        hidMsg = (HIDFn)dlsym(kit, "IndigoHIDMessageForHIDArbitrary");
        if (!mouseMsg || !buttonMsg || !keyMsg) fail(@"This Xcode's SimulatorKit has no Indigo HID messages", 2);

        NSString *problem = nil;
        device = findDevice(developer, @(argv[2]), &problem);
        if (!device) fail(problem, 3);
        if (!booted()) fail(@"The simulator is not booted", 3);
        NSError *error = nil;
        hid = ((id(*)(id, SEL, id, NSError **))objc_msgSend)([objc_getClass("_TtC12SimulatorKit24SimDeviceLegacyHIDClient") alloc], NSSelectorFromString(@"initWithDevice:error:"), device, &error);
        if (!hid) fail([NSString stringWithFormat:@"No input to the simulator: %@", error.localizedDescription ?: @"unknown"], 2);

        ci = [CIContext contextWithOptions:@{kCIContextCacheIntermediates : @NO}];
        srgb = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);

        emit(@{ @"type" : @"ready", @"name" : [device valueForKey:@"name"] ?: @"", @"udid" : @(argv[2]) });
        if (!attachScreen()) emit(@{ @"type" : @"waiting" });
        readInput();

        // The screen can come late (still booting) or be replaced; the device can shut down.
        dispatch_source_t watch = dispatch_source_create(DISPATCH_SOURCE_TYPE_TIMER, 0, 0, dispatch_get_main_queue());
        dispatch_source_set_timer(watch, dispatch_time(DISPATCH_TIME_NOW, NSEC_PER_SEC), NSEC_PER_SEC, NSEC_PER_SEC / 4);
        dispatch_source_set_event_handler(watch, ^{
            if (!booted()) {
                emit(@{ @"type" : @"gone" });
                dispatch_sync(outQueue, ^{});
                exit(0);
            }
            attachScreen();
        });
        dispatch_resume(watch);
        [[NSRunLoop mainRunLoop] run];
    }
    return 0;
}
