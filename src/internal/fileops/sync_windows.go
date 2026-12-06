package fileops

import "os"

// Windows does not support os.File.Sync on directories. Credential replacement
// uses MOVEFILE_WRITE_THROUGH; callers must retain their platform semantics.
func SyncDirectory(*os.File) error { return nil }
