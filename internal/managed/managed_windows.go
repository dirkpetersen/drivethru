package managed

import (
	"context"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	netapi32         = windows.NewLazySystemDLL("netapi32.dll")
	getAadJoinInfo   = netapi32.NewProc("NetGetAadJoinInformation")
	freeAadJoinInfo  = netapi32.NewProc("NetFreeAadJoinInformation")
	deviceJoin       = int32(1) // DSREG_DEVICE_JOIN; 2 is a work account on a personal PC
	errNoAadJoinInfo = "asking Windows for the Entra ID join state"
)

// dsregJoinInfo is the start of DSREG_JOIN_INFO; only joinType is used.
type dsregJoinInfo struct{ joinType int32 }

// managed: the PC is joined to an Active Directory domain or to Entra ID.
func managed(context.Context) (bool, error) {
	var name *uint16
	var status uint32
	if err := windows.NetGetJoinInformation(nil, &name, &status); err != nil {
		return false, fmt.Errorf("asking Windows for the domain join state: %w", err)
	}
	windows.NetApiBufferFree((*byte)(unsafe.Pointer(name)))
	if status == windows.NetSetupDomainName {
		return true, nil
	}
	return entraJoined()
}

func entraJoined() (bool, error) {
	if err := getAadJoinInfo.Find(); err != nil {
		return false, fmt.Errorf("%s: %w", errNoAadJoinInfo, err)
	}
	var info *dsregJoinInfo
	if hr, _, _ := getAadJoinInfo.Call(0, uintptr(unsafe.Pointer(&info))); int32(hr) < 0 {
		return false, fmt.Errorf("%s: error 0x%08x", errNoAadJoinInfo, uint32(hr))
	}
	if info == nil {
		return false, nil
	}
	defer freeAadJoinInfo.Call(uintptr(unsafe.Pointer(info)))
	return info.joinType == deviceJoin, nil
}
