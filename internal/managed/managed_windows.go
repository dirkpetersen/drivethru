package managed

import (
	"context"
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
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

var rules = []rule{
	{"joined to an Active Directory domain", domainJoined},
	{"joined to Entra ID", entraJoined},
	{"Defender for Endpoint", defenderRuns},
}

// OrgAccount reports whether the name of the signed-in user is the one the
// organization gave them. On Windows it always is (owner, 2026-12-29).
func OrgAccount(context.Context) bool { return true }

func domainJoined(context.Context) (bool, error) {
	var name *uint16
	var status uint32
	if err := windows.NetGetJoinInformation(nil, &name, &status); err != nil {
		return false, fmt.Errorf("asking Windows for the domain join state: %w", err)
	}
	windows.NetApiBufferFree((*byte)(unsafe.Pointer(name)))
	return status == windows.NetSetupDomainName, nil
}

// defenderRuns: Defender for Endpoint runs and is onboarded to an
// organization. Its service (Sense) is there on most PCs, but does not run.
func defenderRuns(context.Context) (bool, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows Advanced Threat Protection\Status`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return false, nil // never onboarded
	}
	defer k.Close()
	if v, _, err := k.GetIntegerValue("OnboardingState"); err != nil || v != 1 {
		return false, nil
	}
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return false, fmt.Errorf("asking Windows for the state of Defender for Endpoint: %w", err)
	}
	defer windows.CloseServiceHandle(m)
	s, err := windows.OpenService(m, windows.StringToUTF16Ptr("Sense"), windows.SERVICE_QUERY_STATUS)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("asking Windows for the state of Defender for Endpoint: %w", err)
	}
	defer windows.CloseServiceHandle(s)
	var st windows.SERVICE_STATUS
	if err := windows.QueryServiceStatus(s, &st); err != nil {
		return false, fmt.Errorf("asking Windows for the state of Defender for Endpoint: %w", err)
	}
	return st.CurrentState == windows.SERVICE_RUNNING, nil
}

func entraJoined(context.Context) (bool, error) {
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
