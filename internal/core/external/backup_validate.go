package external

// ValidateBackupConfig checks the same native safety boundary as a real
// external session, without starting an executable or touching the network.
// Restored draft configurations still require the actual installed core's
// version-specific validation before activation.
func ValidateBackupConfig(kind, raw string) error {
	if raw == "" {
		return nil
	}
	_, err := prepare(kind, []byte(raw), 2080, 2081, "backup-validation-synthetic-secret-0000")
	return err
}
