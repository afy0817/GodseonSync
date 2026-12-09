//go:build !windows

package platform

// IsPackaged 는 Windows Microsoft Store(MSIX) 패키지드 앱으로 실행 중인지다.
func IsPackaged() bool { return false }
