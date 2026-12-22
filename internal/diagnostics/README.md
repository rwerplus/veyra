# Local diagnostics acceptance

The Logs page exports fresh authenticated local IPC status and the daemon ring
(not the currently filtered GUI cache). It saves a uniquely named private local
report, never uploads or shares it. A partial report explicitly identifies
unavailable status/log reads; untested checks are listed rather than assumed.
The listener port is daemon-reported, not an independent socket check.
Log events contain fixed category/status codes rather than message text; node
names, addresses, credentials, subscription links, connection metadata,
routing names, raw IPC errors and raw core messages are not serialized.

Remote CI should run the normal full native Go tests on each supported target.
For interactive release acceptance on a real native desktop:

1. Open Logs with the daemon running; search by case-insensitive source/message,
   select DEBUG/WARN/ERROR, pause and browse older pages. New events must not
   shift a frozen page. Refresh/resume must return to the newest page.
2. Export a report; verify the UI displays success only when the local file
   exists and locate it in the OS file browser. Verify current build version,
   daemon read state, core kind/version, reported port and managed TUN state.
3. Export again; both files must remain accessible and distinct.
4. Stop the daemon safely using the intended shutdown UI/fixture, then export
   while IPC is unavailable. The UI must describe a partial report, and JSON
   must omit unavailable runtime fields rather than falsely assert disabled.
5. Use a mock/test backend with fixture secrets and inspect JSON for absence
   (the package's tests cover this). Avoid personal or production credentials.
6. Simulate an unwritable/invalid export root, check the error is visible and
   no prior report was overwritten. No network or system proxy changes should
   happen as part of export.

This verifies the export feature, not real network connectivity or independent
TUN/kill-switch enforcement.
