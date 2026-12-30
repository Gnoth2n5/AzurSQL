package main

import (
	"fmt"
	"os"
	"path/filepath"

	"azursql/internal/config"
)

func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("read %s: %w", src, err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("mkdir for %s: %w", dst, err)
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", dst, err)
	}
	return nil
}

func main() {
	srcIco := filepath.Join("icon", "AzurSQL.ico")
	if _, err := os.Stat(srcIco); err != nil {
		fmt.Fprintf(os.Stderr, "missing required icon file %s: %v\n", srcIco, err)
		os.Exit(1)
	}

	outDir := filepath.Join("build", "windows")
	icoPath := filepath.Join(outDir, "icon.ico")
	if err := copyFile(srcIco, icoPath); err != nil {
		fmt.Fprintf(os.Stderr, "copy ico: %v\n", err)
		os.Exit(1)
	}

	srcPng := filepath.Join("icon", "AzurSQL-icon.png")
	if _, err := os.Stat(srcPng); err == nil {
		if err := copyFile(srcPng, filepath.Join("build", "appicon.png")); err != nil {
			fmt.Fprintf(os.Stderr, "copy appicon.png: %v\n", err)
			os.Exit(1)
		}
	}

	for _, sz := range []int{16, 32, 48, 256} {
		_ = os.Remove(filepath.Join(outDir, fmt.Sprintf("icon-%d.png", sz)))
	}

	// Embed under numeric resource ID #3 so both Windows Explorer (first icon group)
	// and Wails v2 runtime (winc.AppIconID = 3 for titlebar/taskbar/Alt+Tab/dialogs) load it.
	winresJSON := fmt.Sprintf(`{
  "RT_GROUP_ICON": {
    "#3": {
      "0000": "icon.ico"
    }
  },
  "RT_MANIFEST": {
    "#1": {
      "0409": "AzurSQL.exe.manifest"
    }
  },
  "RT_VERSION": {
    "#1": {
      "0000": {
        "fixed": {
          "file_version": "%[1]s.0",
          "product_version": "%[1]s.0"
        },
        "info": {
          "0409": {
            "CompanyName": "AzurSQL",
            "FileDescription": "AzurSQL — Portable Oracle IDE (Pure Go + Wails v2)",
            "FileVersion": "%[1]s.0",
            "InternalName": "AzurSQL",
            "OriginalFilename": "AzurSQL.exe",
            "ProductName": "AzurSQL",
            "ProductVersion": "%[1]s"
          }
        }
      }
    }
  }
}
`, config.AppVersion)
	if err := os.WriteFile(filepath.Join(outDir, "winres.json"), []byte(winresJSON), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write winres.json: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Generated build/windows/icon.ico, build/appicon.png and build/windows/winres.json (#3)")
}
