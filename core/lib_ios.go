//go:build ios && cgo

package main

/*
#include <stdlib.h>
*/
import "C"

import (
	t "core/tun"
	"encoding/json"
	"fmt"
	"runtime/debug"
	"sync"
	"unsafe"

	"github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/listener/sing_tun"
	"github.com/metacubex/mihomo/log"
	"github.com/metacubex/mihomo/tunnel"
	"github.com/metacubex/mihomo/component/resolver"
)

var (
	iosMu       sync.Mutex
	iosListener *sing_tun.Listener
	iosRunning  bool
)

func iosSetErr(errOut **C.char, msg string) {
	if errOut != nil {
		*errOut = C.CString(msg)
	}
}

//export cattbox_core_set_memory_limit
func cattbox_core_set_memory_limit(limitBytes C.longlong, gcPercent C.int) {
	if limitBytes > 0 {
		debug.SetMemoryLimit(int64(limitBytes))
	}
	if gcPercent > 0 {
		debug.SetGCPercent(int(gcPercent))
	}
}

//export cattbox_core_start
func cattbox_core_start(configPath, homeDir, logPath *C.char, tunFd C.int, mtu C.int, errOut **C.char) C.int {
	iosMu.Lock()
	defer iosMu.Unlock()
	if iosRunning {
		iosSetErr(errOut, "core already running")
		return 1
	}
	cfgPath := C.GoString(configPath)
	home := C.GoString(homeDir)

	initParams, _ := json.Marshal(map[string]any{"home-dir": home, "version": 1})
	if !handleInitClash(string(initParams)) {
		iosSetErr(errOut, "initClash failed")
		return 2
	}

	setupParams, _ := json.Marshal(map[string]any{
		"profile-path": cfgPath,
		"test-url":     "https://www.gstatic.com/generate_204",
		"selected-map": map[string]string{},
	})
	result := handleSetupConfig(setupParams)
	if result == nil || result.Message != "" {
		msg := "setupConfig failed"
		if result != nil && result.Message != "" {
			msg = result.Message
		}
		iosSetErr(errOut, msg)
		return 3
	}
	if currentConfig == nil {
		iosSetErr(errOut, "config not loaded")
		return 4
	}

	// 配置里 tun.enable 必须为 false，TUN 由这里用扩展传入的 utun fd 手动起，
	// 避免 updateListeners 里 ReCreateTun 再建一个。
	listener, err := t.Start(
		int(tunFd),
		"",
		constant.TunGvisor,
		true,
		uint32(mtu),
		currentConfig.General.IPv6,
		"",
	)
	if err != nil || listener == nil {
		iosSetErr(errOut, fmt.Sprintf("start tun failed: %v", err))
		return 5
	}
	iosListener = listener
	handleStartListener()
	closeConnections()
	resolver.ResetConnection()
	iosRunning = true
	log.Infoln("[APP] iOS core started, tun address: %v", listener.Address())
	_ = tunnel.Tunnel
	return 0
}

//export cattbox_core_stop
func cattbox_core_stop() {
	iosMu.Lock()
	defer iosMu.Unlock()
	if iosListener != nil {
		_ = iosListener.Close()
		iosListener = nil
	}
	handleStopListener()
	iosRunning = false
}

//export cattbox_core_reload
func cattbox_core_reload(configPath *C.char, errOut **C.char) C.int {
	iosMu.Lock()
	defer iosMu.Unlock()
	setupParams, _ := json.Marshal(map[string]any{
		"profile-path": C.GoString(configPath),
		"test-url":     "https://www.gstatic.com/generate_204",
		"selected-map": map[string]string{},
	})
	result := handleSetupConfig(setupParams)
	if result == nil || result.Message != "" {
		msg := "setupConfig failed"
		if result != nil && result.Message != "" {
			msg = result.Message
		}
		iosSetErr(errOut, msg)
		return 1
	}
	return 0
}

//export cattbox_core_is_running
func cattbox_core_is_running() C.int {
	iosMu.Lock()
	defer iosMu.Unlock()
	if iosRunning {
		return 1
	}
	return 0
}

//export cattbox_free_string
func cattbox_free_string(s *C.char) {
	C.free(unsafe.Pointer(s))
}
