//go:build windows

package platform

import (
	"fmt"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const msixStartupTaskID = "GodseonSyncStartup"

var (
	packagedOnce sync.Once
	packagedVal  bool

	procGetCurrentPackageFullName = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetCurrentPackageFullName")

	iidStartupTaskStatics = windows.GUID{Data1: 0xEE5B60BD, Data2: 0xA148, Data3: 0x41A7, Data4: [8]byte{0xB2, 0x6E, 0xE8, 0xB8, 0x8A, 0x1E, 0x62, 0xF8}}
	iidAsyncInfo          = windows.GUID{Data1: 0x00000036, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
)

// IsPackaged 는 Windows Microsoft Store(MSIX) 패키지드 앱으로 실행 중인지다.
func IsPackaged() bool {
	packagedOnce.Do(func() {
		const (
			errInsufficientBuffer = 122
			appmodelErrNoPackage  = 15700
		)
		if err := procGetCurrentPackageFullName.Find(); err != nil {
			return
		}
		var length uint32
		rc, _, _ := procGetCurrentPackageFullName.Call(uintptr(unsafe.Pointer(&length)), 0)
		packagedVal = rc != appmodelErrNoPackage && (rc == 0 || rc == errInsufficientBuffer)
	})
	return packagedVal
}

func waitAsyncOperation(op *comObject) error {
	info, err := op.query(&iidAsyncInfo)
	if err != nil {
		return err
	}
	defer info.release()

	deadline := time.Now().Add(5 * time.Second)
	for {
		var status int32
		if hr := info.call(7, uintptr(unsafe.Pointer(&status))); hr != 0 { // IAsyncInfo::get_Status
			return fmt.Errorf("IAsyncInfo.Status: 0x%08x", hr)
		}
		switch status {
		case 0: // Started
			if time.Now().After(deadline) {
				return fmt.Errorf("WinRT async operation timed out")
			}
			time.Sleep(10 * time.Millisecond)
		case 1: // Completed
			return nil
		case 2: // Canceled
			return fmt.Errorf("WinRT async operation canceled")
		default: // Error (3)
			var errCode uint32
			_ = info.call(8, uintptr(unsafe.Pointer(&errCode))) // IAsyncInfo::get_ErrorCode
			return fmt.Errorf("WinRT async operation failed: 0x%08x", errCode)
		}
	}
}

func withStartupTask(fn func(task *comObject) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr, _, _ := procRoInitialize.Call(1); hr == 0 || hr == 1 {
		defer procRoUninitialize.Call()
	}

	statics, err := factory("Windows.ApplicationModel.StartupTask", &iidStartupTaskStatics)
	if err != nil {
		return err
	}
	defer statics.release()

	taskID, freeID, err := hstring(msixStartupTaskID)
	if err != nil {
		return err
	}
	defer freeID()

	var op *comObject
	if hr := statics.call(7, taskID, uintptr(unsafe.Pointer(&op))); hr != 0 { // IStartupTaskStatics::GetAsync
		return fmt.Errorf("StartupTask.GetAsync: 0x%08x", hr)
	}
	defer op.release()
	if err := waitAsyncOperation(op); err != nil {
		return err
	}

	var task *comObject
	if hr := op.call(8, uintptr(unsafe.Pointer(&task))); hr != 0 { // IAsyncOperation<StartupTask>::GetResults
		return fmt.Errorf("StartupTask.GetResults: 0x%08x", hr)
	}
	defer task.release()

	return fn(task)
}

func msixAutostartEnabled() bool {
	var enabled bool
	_ = withStartupTask(func(task *comObject) error {
		var state int32
		if hr := task.call(8, uintptr(unsafe.Pointer(&state))); hr != 0 { // IStartupTask::get_State
			return fmt.Errorf("StartupTask.State: 0x%08x", hr)
		}
		enabled = state == 2 || state == 4 // Enabled | EnabledByPolicy
		return nil
	})
	return enabled
}

func setMsixAutostart(enabled bool) error {
	return withStartupTask(func(task *comObject) error {
		if !enabled {
			if hr := task.call(7); hr != 0 { // IStartupTask::Disable
				return fmt.Errorf("StartupTask.Disable: 0x%08x", hr)
			}
			return nil
		}
		var op *comObject
		if hr := task.call(6, uintptr(unsafe.Pointer(&op))); hr != 0 { // IStartupTask::RequestEnableAsync
			return fmt.Errorf("StartupTask.RequestEnableAsync: 0x%08x", hr)
		}
		defer op.release()
		if err := waitAsyncOperation(op); err != nil {
			return err
		}
		var state int32
		if hr := op.call(8, uintptr(unsafe.Pointer(&state))); hr != 0 { // IAsyncOperation<StartupTaskState>::GetResults
			return fmt.Errorf("StartupTask.RequestEnable.GetResults: 0x%08x", hr)
		}
		if state != 2 && state != 4 {
			return fmt.Errorf("Windows 시작 앱 설정에서 Godseon Sync 자동 실행이 비활성화되어 있습니다 (state=%d)", state)
		}
		return nil
	})
}
