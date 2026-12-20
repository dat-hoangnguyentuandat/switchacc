//go:build windows

// Reconstructed from Uninstall.exe (.text 0x1401b9420..0x1401ba1e0)
// Source build: switchacc v1.5.25 (commit 358335d22ffa1fc1fca4a3630fb08526827f94f4, go1.27.4)

package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"switchacc/internal/core/version"

	"golang.org/x/sys/windows"
)

func main() {
	var (
		targetDir         string
		desktopDir        string
		productCode       string
		uiLevel           int
		silent            bool
		silentShort       bool
		uninstall         bool
		msiStopApp        bool
		msiPostInstall    bool
		msiUninstallPurge bool
		msiLaunch         bool
		showVersion       bool
	)

	flag.StringVar(&targetDir, "target-dir", "", "Custom installation/uninstallation directory")
	flag.StringVar(&desktopDir, "desktop-dir", "", "Custom Desktop directory for shortcut")
	flag.StringVar(&productCode, "product-code", "", "MSI ProductCode GUID")
	flag.IntVar(&uiLevel, "ui-level", 0, "MSI UILevel property (<= 2 indicates silent auto-update)")
	flag.BoolVar(&silent, "silent", false, "Run silently without dialog prompts")
	flag.BoolVar(&silentShort, "S", false, "Run silently (shorthand)")
	flag.BoolVar(&uninstall, "uninstall", false, "Run interactive or silent uninstaller")
	flag.BoolVar(&msiStopApp, "msi-stop-app", false, "Internal MSI helper: stop running switchacc.exe and legacy processes")
	flag.BoolVar(&msiPostInstall, "msi-post-install", false, "Internal MSI helper: provision runtime directories, migrate legacy data, and save install metadata")
	flag.BoolVar(&msiUninstallPurge, "msi-uninstall-purge", false, "Internal MSI helper: purge remaining files and registry keys")
	flag.BoolVar(&msiLaunch, "msi-launch", false, "Internal MSI helper: launch installed switchacc.exe")
	flag.BoolVar(&showVersion, "version", false, "Print version")
	flag.Parse()

	if showVersion {
		fmt.Println(version.GetBuildInfo())
		return
	}

	if msiStopApp {
		StopRunningApplication()
		return
	}

	if msiPostInstall {
		if err := RunMsiPostInstall(targetDir, desktopDir, productCode, uiLevel); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	if msiUninstallPurge {
		root, err := RunMsiUninstallPurge(targetDir, desktopDir, "", "", "")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if root != "" {
			_ = ScheduleDeferredDirRemoval(root)
		}
		return
	}

	if msiLaunch {
		_ = LaunchInstalledApplication(targetDir)
		return
	}

	isSilent := silent || silentShort
	if uninstall || len(os.Args) <= 1 {
		runUninstallFlow(targetDir, desktopDir, productCode, isSilent)
		return
	}
}

func runUninstallFlow(targetDir, desktopDir, productCode string, silent bool) {
	if !silent {
		msg := fmt.Sprintf("Are you sure you want to uninstall switchacc and remove its local data?")
		res := showMessageBox(msg, "Uninstall switchacc", windows.MB_YESNO|windows.MB_ICONQUESTION)
		const idYes = 6
		if res != idYes {
			return
		}
	}

	normTarget := NormalizeMsiTargetDir(targetDir)
	code := strings.TrimSpace(productCode)
	if code == "" {
		code = ReadRegisteredMsiProductCode(defaultInstallRegKey)
	}
	root := ResolveUninstallRoot(normTarget, defaultUninstallRegKey)

	if code != "" {
		if err := TriggerMsiUninstall(code, silent); err != nil {
			if !silent {
				showMessageBox(fmt.Sprintf("MSI uninstaller failed: %v", err), "Uninstall switchacc", windows.MB_OK|windows.MB_ICONERROR)
			} else {
				fmt.Fprintln(os.Stderr, err)
			}
			os.Exit(1)
		}
		if root != "" {
			if _, err := os.Stat(root); err == nil {
				_ = ScheduleDeferredDirRemoval(root)
			}
		}
		if !silent {
			showMessageBox(fmt.Sprintf("switchacc has been uninstalled."), "Uninstall switchacc", windows.MB_OK|windows.MB_ICONINFORMATION)
		}
		return
	}

	purgedRoot, err := RunMsiUninstallPurge(normTarget, desktopDir, "", "", "")
	if err != nil {
		if !silent {
			showMessageBox(fmt.Sprintf("Uninstallation failed: %v", err), "Uninstall switchacc", windows.MB_OK|windows.MB_ICONERROR)
		} else {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(1)
	}
	if purgedRoot != "" {
		_ = ScheduleDeferredDirRemoval(purgedRoot)
	}
	if !silent {
		showMessageBox(fmt.Sprintf("switchacc has been uninstalled."), "Uninstall switchacc", windows.MB_OK|windows.MB_ICONINFORMATION)
	}
}

func showMessageBox(text, caption string, flags uint32) int32 {
	tPtr, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return 0
	}
	cPtr, err := windows.UTF16PtrFromString(caption)
	if err != nil {
		return 0
	}
	ret, _ := windows.MessageBox(0, tPtr, cPtr, flags)
	return ret
}
