package bracket_test

import (
	"opentdmni/internal/domain/idgen"
	"opentdmni/internal/infrastructure/identity"
)

// Preview groups get an ID, which the server's generator provides.
func init() { idgen.Register(identity.NewUUIDGenerator()) }
