AzurSQL Portable v1.3.3 (Windows x64)
=====================================

Portable Oracle Database IDE built with Pure Go (CGO_ENABLED=0), go-ora/v2, modernc.org/sqlite, and Wails v2 (WebView2).

How to Run:
1. Copy AzurSQL.exe into any writable folder (e.g. D:\App\AzurSQL\).
2. Double-click AzurSQL.exe (Windows 10/11 includes WebView2; no Admin rights or Oracle Instant Client required).
3. On first launch, AzurSQL automatically creates .\data\azursql.db beside AzurSQL.exe with Windows DPAPI encrypted credentials.

Shortcuts:
- F8         Execute SQL / Compile PL/SQL / Run Test
- F5         Explain Plan
- Shift+Esc  Break running execution
- F10        Commit current tab transaction
- Shift+F10  Rollback current tab transaction
- Ctrl+E     Recall Query History (FTS5) & SQL Snippets
- Ctrl+B     Toggle Left Sidebar
- Ctrl+N     New SQL Window
- Ctrl+Tab   Switch open tabs
