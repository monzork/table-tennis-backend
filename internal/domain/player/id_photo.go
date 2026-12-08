package player

// MaxIDUploadBytes caps an uploaded ID photo's file size.
const MaxIDUploadBytes = 4 << 20

// PhotoSanitizer checks an uploaded ID photo by its content and returns a
// version safe to store.
type PhotoSanitizer func(data []byte) ([]byte, error)
