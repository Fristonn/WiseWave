//go:build windows && (amd64 || arm64)

package player

import (
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	audioEndpointCheckInterval  = 2 * time.Second
	audioLatencyRefreshInterval = 30 * time.Second
	renderEndpoint              = 0
	consoleRole                 = 0
	comRelease                  = 2
	getDefaultAudioEndpoint     = 4
	audioEndpointActivate       = 3
	audioEndpointGetID          = 5
	audioClientInitialize       = 3
	audioClientGetBufferSize    = 4
	audioClientGetStreamLatency = 5
	audioClientGetMixFormat     = 8
	audioClientStart            = 10
	audioClientStop             = 11
	audioClientGetService       = 14
	audioRenderGetBuffer        = 3
	audioRenderReleaseBuffer    = 4
	audioClockGetFrequency      = 3
	audioClockGetPosition       = 4
	audioBufferSilent           = 2
	audioSharedMode             = 0
	audioNoPersist              = 0x00080000
	referenceTimePerSecond      = 10_000_000
)

var (
	createAudioCOMInstance  = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")
	mmDeviceEnumeratorClass = windows.GUID{Data1: 0xbcde0395, Data2: 0xe52f, Data3: 0x467c, Data4: [8]byte{0x8e, 0x3d, 0xc4, 0x57, 0x92, 0x91, 0x69, 0x2e}}
	mmDeviceEnumeratorIID   = windows.GUID{Data1: 0xa95664d2, Data2: 0x9614, Data3: 0x4f35, Data4: [8]byte{0xa7, 0x46, 0xde, 0x8d, 0xb6, 0x36, 0x17, 0xe6}}
	audioClientIID          = windows.GUID{Data1: 0x1cb9ad4c, Data2: 0xdbfa, Data3: 0x4c32, Data4: [8]byte{0xb1, 0x78, 0xc2, 0xf5, 0x68, 0xa7, 0x03, 0xb2}}
	audioRenderClientIID    = windows.GUID{Data1: 0xf294acfc, Data2: 0x3146, Data3: 0x4483, Data4: [8]byte{0xa7, 0xbf, 0xad, 0xdc, 0xa7, 0xc2, 0x60, 0xe2}}
	audioClockIID           = windows.GUID{Data1: 0xcd63314f, Data2: 0x3fba, Data3: 0x4a1b, Data4: [8]byte{0x81, 0x2c, 0xef, 0x96, 0x35, 0x87, 0x28, 0xe7}}
	audioCounter            = windows.NewLazySystemDLL("kernel32.dll").NewProc("QueryPerformanceCounter")
	audioCounterFrequency   = windows.NewLazySystemDLL("kernel32.dll").NewProc("QueryPerformanceFrequency")
)

type audioOutputLatency struct {
	nextCheck  time.Time
	checking   atomic.Bool
	value      atomic.Int32
	endpointID string
	measuredAt time.Time
}

func (l *audioOutputLatency) milliseconds() int {
	now := time.Now()
	if !now.Before(l.nextCheck) && l.checking.CompareAndSwap(false, true) {
		l.nextCheck = now.Add(audioEndpointCheckInterval)
		go func() {
			defer l.checking.Store(false)
			l.refresh()
		}()
	}
	return int(l.value.Load())
}

type audioCOMObject struct {
	vtable *[15]uintptr
}

//go:uintptrescapes
func callAudioCOM(object *audioCOMObject, method int, args ...uintptr) uintptr {
	var params [7]uintptr
	params[0] = uintptr(unsafe.Pointer(object))
	count := copy(params[1:], args)
	result, _, _ := syscall.SyscallN(object.vtable[method], params[:count+1]...)
	return result
}

func (l *audioOutputLatency) refresh() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	switch err {
	case nil, syscall.Errno(windows.S_FALSE):
		defer windows.CoUninitialize()
	case syscall.Errno(windows.RPC_E_CHANGED_MODE):
	default:
		l.value.Store(0)
		return
	}

	var enumerator *audioCOMObject
	result, _, _ := createAudioCOMInstance.Call(
		uintptr(unsafe.Pointer(&mmDeviceEnumeratorClass)), 0, windows.CLSCTX_INPROC_SERVER,
		uintptr(unsafe.Pointer(&mmDeviceEnumeratorIID)), uintptr(unsafe.Pointer(&enumerator)),
	)
	if result != 0 || enumerator == nil {
		l.value.Store(0)
		return
	}
	defer callAudioCOM(enumerator, comRelease)

	var endpoint *audioCOMObject
	if callAudioCOM(enumerator, getDefaultAudioEndpoint, renderEndpoint, consoleRole, uintptr(unsafe.Pointer(&endpoint))) != 0 || endpoint == nil {
		l.value.Store(0)
		return
	}
	defer callAudioCOM(endpoint, comRelease)

	var id *uint16
	if callAudioCOM(endpoint, audioEndpointGetID, uintptr(unsafe.Pointer(&id))) != 0 || id == nil {
		l.value.Store(0)
		return
	}
	endpointID := windows.UTF16PtrToString(id)
	windows.CoTaskMemFree(unsafe.Pointer(id))
	if endpointID == l.endpointID && l.value.Load() > 0 && time.Since(l.measuredAt) < audioLatencyRefreshInterval {
		return
	}

	l.value.Store(wasapiEndpointLatency(endpoint))
	l.endpointID = endpointID
	l.measuredAt = time.Now()
}

func wasapiEndpointLatency(endpoint *audioCOMObject) int32 {
	var client *audioCOMObject
	if callAudioCOM(endpoint, audioEndpointActivate, uintptr(unsafe.Pointer(&audioClientIID)), windows.CLSCTX_INPROC_SERVER, 0, uintptr(unsafe.Pointer(&client))) != 0 || client == nil {
		return 0
	}
	defer callAudioCOM(client, comRelease)

	var mixFormat unsafe.Pointer
	if callAudioCOM(client, audioClientGetMixFormat, uintptr(unsafe.Pointer(&mixFormat))) != 0 || mixFormat == nil {
		return 0
	}
	defer windows.CoTaskMemFree(mixFormat)
	if callAudioCOM(client, audioClientInitialize, audioSharedMode, audioNoPersist, 0, 0, uintptr(mixFormat), 0) != 0 {
		return 0
	}

	var latency100ns int64
	if callAudioCOM(client, audioClientGetStreamLatency, uintptr(unsafe.Pointer(&latency100ns))) != 0 || latency100ns <= 0 {
		latency100ns = measureAudioClockLatency(client)
	}
	return int32((time.Duration(latency100ns) * 100).Round(time.Millisecond).Milliseconds())
}

func measureAudioClockLatency(client *audioCOMObject) int64 {
	var render, clock *audioCOMObject
	if callAudioCOM(client, audioClientGetService, uintptr(unsafe.Pointer(&audioRenderClientIID)), uintptr(unsafe.Pointer(&render))) != 0 || render == nil {
		return 0
	}
	defer callAudioCOM(render, comRelease)
	if callAudioCOM(client, audioClientGetService, uintptr(unsafe.Pointer(&audioClockIID)), uintptr(unsafe.Pointer(&clock))) != 0 || clock == nil {
		return 0
	}
	defer callAudioCOM(clock, comRelease)

	var frames uint32
	var buffer unsafe.Pointer
	if callAudioCOM(client, audioClientGetBufferSize, uintptr(unsafe.Pointer(&frames))) != 0 || frames == 0 ||
		callAudioCOM(render, audioRenderGetBuffer, uintptr(frames), uintptr(unsafe.Pointer(&buffer))) != 0 ||
		callAudioCOM(render, audioRenderReleaseBuffer, uintptr(frames), audioBufferSilent) != 0 {
		return 0
	}

	var clockRate, counterRate, start uint64
	result, _, _ := audioCounterFrequency.Call(uintptr(unsafe.Pointer(&counterRate)))
	if result == 0 || counterRate == 0 || callAudioCOM(clock, audioClockGetFrequency, uintptr(unsafe.Pointer(&clockRate))) != 0 || clockRate == 0 {
		return 0
	}
	result, _, _ = audioCounter.Call(uintptr(unsafe.Pointer(&start)))
	if result == 0 || callAudioCOM(client, audioClientStart) != 0 {
		return 0
	}
	defer callAudioCOM(client, audioClientStop)

	startTime := start/counterRate*referenceTimePerSecond + start%counterRate*referenceTimePerSecond/counterRate
	deadline := time.Now().Add(400 * time.Millisecond)
	for time.Now().Before(deadline) {
		var position, timestamp uint64
		result := callAudioCOM(clock, audioClockGetPosition, uintptr(unsafe.Pointer(&position)), uintptr(unsafe.Pointer(&timestamp)))
		if result == 0 && position > 0 {
			positionTime := position/clockRate*referenceTimePerSecond + position%clockRate*referenceTimePerSecond/clockRate
			return max(0, int64(timestamp)-int64(startTime)-int64(positionTime))
		}
		if int32(result) < 0 {
			return 0
		}
		time.Sleep(2 * time.Millisecond)
	}
	return 0
}
