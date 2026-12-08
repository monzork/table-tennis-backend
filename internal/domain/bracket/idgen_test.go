package bracket_test

import (
	"table-tennis-backend/internal/domain/idgen"
	"table-tennis-backend/internal/infrastructure/identity"
)

// Preview groups get an ID, which the server's generator provides.
func init() { idgen.Register(identity.NewUUIDGenerator()) }
