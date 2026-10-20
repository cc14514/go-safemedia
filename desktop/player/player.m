// 原生播放视图（Objective-C）：AVSampleBufferDisplayLayer 出画面、AVSampleBufferAudioRenderer
// 出声音、AVSampleBufferRenderSynchronizer 提供统一时钟。
//
// 为什么自己写而不是用 <video>：桌面外壳的 webview 是 WKWebView（Safari 引擎），
// 不认 mkv，更不解 Xvid/Sorenson 这类老编码。解码交给内嵌的 ffmpeg（见 media.go），
// 这里只负责把解码好的帧/音频块交给系统合成。
//
// 明文红线：这里收到的都是内存里的帧数据，不写磁盘、不经环回。
#import <AppKit/AppKit.h>
#import <AVFoundation/AVFoundation.h>
#import <CoreMedia/CoreMedia.h>
#import <CoreMedia/CMBlockBuffer.h>
#import <CoreVideo/CoreVideo.h>

#include "player.h"

// ---------------------------------------------------------------------------
// SMPlayerView：铺在 webview 之上的纯像素视图。
// 故意 hitTest 返回 nil —— 鼠标事件穿透给下面的 webview，
// 于是所有交互（点击暂停、进度条、快捷键）都由页面里的 HTML 负责。
// ---------------------------------------------------------------------------
// macOS 15 起 AVSampleBufferDisplayLayer 的 enqueue/ready/flush/status 都标记为弃用，
// 改用 sampleBufferRenderer。两者协议相同，这里统一取一个「渲染器」。
static id<AVQueuedSampleBufferRendering> video_renderer(AVSampleBufferDisplayLayer *layer) {
	if ([layer respondsToSelector:@selector(sampleBufferRenderer)]) {
		return layer.sampleBufferRenderer;
	}
	return layer;
}

#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"

// 渲染器的错误对象：新 SDK 用 sampleBufferRenderer.error，旧的是 layer.error。
static NSError *video_renderer_error(AVSampleBufferDisplayLayer *layer) {
	id<AVQueuedSampleBufferRendering> r = video_renderer(layer);
	if ([r respondsToSelector:@selector(error)]) {
		return [(id)r error];
	}
	return nil;
}

static AVQueuedSampleBufferRenderingStatus video_status(AVSampleBufferDisplayLayer *layer) {
	if ([layer respondsToSelector:@selector(sampleBufferRenderer)]) {
		return layer.sampleBufferRenderer.status;
	}
	return layer.status;
}

static void video_flush_all(AVSampleBufferDisplayLayer *layer) {
	if ([layer respondsToSelector:@selector(sampleBufferRenderer)]) {
		[layer.sampleBufferRenderer flush];
	} else {
		[layer flush];
	}
	// 清掉最后一张画面，避免锁定后还留着上一帧。
	[layer flushAndRemoveImage];
}

#pragma clang diagnostic pop

@interface SMPlayerView : NSView
@property(nonatomic, strong) AVSampleBufferDisplayLayer *displayLayer;
@end

@implementation SMPlayerView

- (instancetype)initWithFrame:(NSRect)frame {
	self = [super initWithFrame:frame];
	if (self) {
		self.wantsLayer = YES;
		_displayLayer = [AVSampleBufferDisplayLayer layer];
		_displayLayer.videoGravity = AVLayerVideoGravityResizeAspect;
		_displayLayer.backgroundColor = CGColorGetConstantColor(kCGColorBlack);
		[self.layer addSublayer:_displayLayer];
	}
	return self;
}

- (BOOL)isFlipped { return NO; }

- (void)layout {
	[super layout];
	self.displayLayer.frame = self.bounds;
}

// 穿透：让页面拿到点击。
- (NSView *)hitTest:(NSPoint)point { return nil; }

@end

// ---------------------------------------------------------------------------
// SMPlayer：一次播放会话。
// ---------------------------------------------------------------------------
typedef struct {
	int width, height;
	double duration;
	int hasVideo, hasAudio;
} SMPlayerInfo;

@interface SMPlayer : NSObject
@property(nonatomic, strong) SMPlayerView *view;
@property(nonatomic, strong) AVSampleBufferAudioRenderer *audio;
@property(nonatomic, strong) AVSampleBufferRenderSynchronizer *sync;
@property(nonatomic, strong) dispatch_queue_t feed;
@property(nonatomic) BOOL closed;
@end

@implementation SMPlayer

- (instancetype)initWithFrame:(NSRect)frame {
	self = [super init];
	if (self) {
		_view = [[SMPlayerView alloc] initWithFrame:frame];
		_audio = [AVSampleBufferAudioRenderer new];
		_sync = [AVSampleBufferRenderSynchronizer new];
		[_sync addRenderer:_audio];
		// 视频层跟随音频时钟（没有音轨时由 synchronizer 自身的时钟走）。
		_view.displayLayer.controlTimebase = _sync.timebase;
		_feed = dispatch_queue_create("com.cc14514.safemedia.player", DISPATCH_QUEUE_SERIAL);
	}
	return self;
}

@end

// 注册表：Go 侧拿整数句柄换回对象，避免把 Objective-C 指针放进 Go 的 GC 视野。
static NSMutableDictionary<NSNumber *, SMPlayer *> *gPlayers = nil;
static int64_t gNextPlayer = 1;

static SMPlayer *player_for(int64_t h) {
	@synchronized([SMPlayer class]) {
		if (!gPlayers) return nil;
		return gPlayers[@(h)];
	}
}

SMPlayerHandle sm_player_new(double x, double y, double w, double h) {
	SMPlayer *p = [[SMPlayer alloc] initWithFrame:NSMakeRect(x, y, w, h)];
	@synchronized([SMPlayer class]) {
		if (!gPlayers) gPlayers = [NSMutableDictionary new];
		int64_t handle = gNextPlayer++;
		gPlayers[@(handle)] = p;
		return handle;
	}
}

// 把视图挂到宿主窗口的 contentView 上（Wails 的 webview 也在那里）。
int sm_player_attach(SMPlayerHandle handle) {
	SMPlayer *p = player_for(handle);
	if (!p) return 0;
	NSWindow *win = [NSApp mainWindow] ?: [NSApp keyWindow];
	if (!win) {
		for (NSWindow *w in [NSApp windows]) {
			if (w.isVisible && w.contentView) { win = w; break; }
		}
	}
	if (!win || !win.contentView) return 0;
	[win.contentView addSubview:p.view positioned:NSWindowAbove relativeTo:nil];
	[p.view setFrame:p.view.frame];
	return 1;
}

void sm_player_set_frame(SMPlayerHandle handle, double x, double y, double w, double h) {
	SMPlayer *p = player_for(handle);
	if (!p) return;
	dispatch_async(dispatch_get_main_queue(), ^{
		p.view.frame = NSMakeRect(x, y, w, h);
	});
}

void sm_player_set_hidden(SMPlayerHandle handle, int hidden) {
	SMPlayer *p = player_for(handle);
	if (!p) return;
	dispatch_async(dispatch_get_main_queue(), ^{
		p.view.hidden = hidden != 0;
	});
}

// ---- 出帧 ----

// sm_player_enqueue_video 交一帧 BGRA 到显示层。返回 0 表示当前不接受更多数据。
int sm_player_enqueue_video(SMPlayerHandle handle, const uint8_t *pixels, int w, int h,
							int stride, double pts, double dur) {
	SMPlayer *p = player_for(handle);
	if (!p || !pixels || w <= 0 || h <= 0) return 0;
	if (![video_renderer(p.view.displayLayer) isReadyForMoreMediaData]) return 0;

	NSDictionary *attrs = @{
		(__bridge NSString *)kCVPixelBufferIOSurfacePropertiesKey : @{},
		(__bridge NSString *)kCVPixelBufferMetalCompatibilityKey : @YES,
	};
	CVPixelBufferRef pb = NULL;
	CVReturn cv = CVPixelBufferCreate(kCFAllocatorDefault, (size_t)w, (size_t)h,
									  kCVPixelFormatType_32BGRA,
									  (__bridge CFDictionaryRef)attrs, &pb);
	if (cv != kCVReturnSuccess || !pb) return 0;

	CVPixelBufferLockBaseAddress(pb, 0);
	void *dst = CVPixelBufferGetBaseAddress(pb);
	size_t dstStride = CVPixelBufferGetBytesPerRow(pb);
	for (int y = 0; y < h; y++) {
		memcpy((uint8_t *)dst + (size_t)y * dstStride, pixels + (size_t)y * stride, (size_t)w * 4);
	}
	CVPixelBufferUnlockBaseAddress(pb, 0);

	CMVideoFormatDescriptionRef fmt = NULL;
	OSStatus st = CMVideoFormatDescriptionCreateForImageBuffer(kCFAllocatorDefault, pb, &fmt);
	if (st != noErr) {
		CVPixelBufferRelease(pb);
		return 0;
	}
	CMTime ts = CMTimeMakeWithSeconds(pts, 600);
	CMTime d = CMTimeMakeWithSeconds(dur > 0 ? dur : 1.0 / 30.0, 600);
	CMSampleTimingInfo timing = {.duration = d, .presentationTimeStamp = ts, .decodeTimeStamp = kCMTimeInvalid};
	CMSampleBufferRef sb = NULL;
	st = CMSampleBufferCreateReadyWithImageBuffer(kCFAllocatorDefault, pb, fmt, &timing, &sb);
	CVPixelBufferRelease(pb);
	CFRelease(fmt);
	if (st != noErr) return 0;

	[video_renderer(p.view.displayLayer) enqueueSampleBuffer:sb];
	CFRelease(sb);
	return 1;
}

// sm_player_enqueue_audio 交一段 S16LE 交错立体声。
int sm_player_enqueue_audio(SMPlayerHandle handle, const uint8_t *pcm, int frames,
							double pts) {
	SMPlayer *p = player_for(handle);
	if (!p || !pcm || frames <= 0) return 0;
	if (!p.audio.readyForMoreMediaData) return 0;

	static AudioStreamBasicDescription asbd;
	asbd.mSampleRate = 48000;
	asbd.mFormatID = kAudioFormatLinearPCM;
	asbd.mFormatFlags = kAudioFormatFlagIsSignedInteger | kAudioFormatFlagIsPacked;
	asbd.mFramesPerPacket = 1;
	asbd.mChannelsPerFrame = 2;
	asbd.mBitsPerChannel = 16;
	asbd.mBytesPerFrame = 4;
	asbd.mBytesPerPacket = 4;

	CMAudioFormatDescriptionRef fmt = NULL;
	if (CMAudioFormatDescriptionCreate(kCFAllocatorDefault, &asbd, 0, NULL, 0, NULL, NULL, &fmt) != noErr)
		return 0;

	CMBlockBufferRef bb = NULL;
	size_t bytes = (size_t)frames * 4;
	if (CMBlockBufferCreateWithMemoryBlock(kCFAllocatorDefault, NULL, bytes, kCFAllocatorDefault,
										   NULL, 0, bytes, kCMBlockBufferAssureMemoryNowFlag, &bb) != noErr) {
		CFRelease(fmt);
		return 0;
	}
	CMBlockBufferReplaceDataBytes(pcm, bb, 0, bytes);

	CMSampleTimingInfo timing = {
		.duration = CMTimeMake(1, 48000),
		.presentationTimeStamp = CMTimeMakeWithSeconds(pts, 48000),
		.decodeTimeStamp = kCMTimeInvalid,
	};
	CMSampleBufferRef sb = NULL;
	OSStatus st = CMSampleBufferCreate(kCFAllocatorDefault, bb, true, NULL, NULL, fmt,
									   (CMItemCount)frames, 1, &timing, 0, NULL, &sb);
	CFRelease(bb);
	CFRelease(fmt);
	if (st != noErr) return 0;

	[p.audio enqueueSampleBuffer:sb];
	CFRelease(sb);
	return 1;
}

// ---- 时钟与状态 ----

void sm_player_start_clock(SMPlayerHandle handle, double atSeconds) {
	SMPlayer *p = player_for(handle);
	if (!p) return;
	[p.sync setRate:1.0 time:CMTimeMakeWithSeconds(atSeconds, 600)];
}

void sm_player_set_clock(SMPlayerHandle handle, double atSeconds) {
	SMPlayer *p = player_for(handle);
	if (!p) return;
	float rate = p.sync.rate;
	[p.sync setRate:rate time:CMTimeMakeWithSeconds(atSeconds, 600)];
}

void sm_player_pause_clock(SMPlayerHandle handle) {
	SMPlayer *p = player_for(handle);
	if (!p) return;
	[p.sync setRate:0.0 time:kCMTimeInvalid];
}

double sm_player_position(SMPlayerHandle handle) {
	SMPlayer *p = player_for(handle);
	if (!p) return -1;
	CMTime t = [p.sync currentTime];
	if (!CMTIME_IS_VALID(t)) return 0;
	double s = CMTimeGetSeconds(t);
	return isfinite(s) ? s : 0;
}

void sm_player_flush(SMPlayerHandle handle) {
	SMPlayer *p = player_for(handle);
	if (!p) return;
	[video_renderer(p.view.displayLayer) flush];
	[p.audio flush];
}

void sm_player_set_volume(SMPlayerHandle handle, double v) {
	SMPlayer *p = player_for(handle);
	if (!p) return;
	if (v < 0) v = 0;
	if (v > 1) v = 1;
	p.audio.volume = (float)v;
}

int sm_player_video_failed(SMPlayerHandle handle) {
	SMPlayer *p = player_for(handle);
	if (!p) return 1;
	return video_status(p.view.displayLayer) == AVQueuedSampleBufferRenderingStatusFailed ? 1 : 0;
}

void sm_player_stats(SMPlayerHandle handle, char *buf, int n) {
	SMPlayer *p = player_for(handle);
	if (!p || n <= 0) {
		snprintf(buf, (size_t)n, "missing");
		return;
	}
	double clock = 0;
	CMTime t = [p.sync currentTime];
	if (CMTIME_IS_VALID(t)) {
		double s = CMTimeGetSeconds(t);
		if (isfinite(s)) clock = s;
	}
	snprintf(buf, (size_t)n, "%d,%d,%.3f,%d,%lu",
			 (int)video_status(p.view.displayLayer),
			 (int)p.audio.status,
			 clock,
			 [video_renderer(p.view.displayLayer) isReadyForMoreMediaData] ? 1 : 0,
			 (unsigned long)(video_renderer_error(p.view.displayLayer) ? 1UL : 0UL));
}

void sm_player_close(SMPlayerHandle handle) {
	SMPlayer *p = player_for(handle);
	if (!p) return;
	@synchronized([SMPlayer class]) {
		[gPlayers removeObjectForKey:@(handle)];
	}
	dispatch_async(dispatch_get_main_queue(), ^{
		[p.sync setRate:0.0 time:kCMTimeInvalid];
		video_flush_all(p.view.displayLayer);
		[p.audio flush];
		[p.view removeFromSuperview];
	});
}