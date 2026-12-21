// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package client

import (
	"strings"

	"github.com/google/uuid"
)

// IsUUID reports whether id is a UUID in the standard 36-character form, in any
// letter case. uuid.Parse alone also accepts braces, a urn:uuid: prefix and bare
// hex, which Prism does not take as an extId.
func IsUUID(id string) bool {
	if len(id) != 36 {
		return false
	}
	_, err := uuid.Parse(id)
	return err == nil
}

// lookupID is the form of a configured UUID sent to Prism: lowercase, as Prism
// reports extIds. UUIDs are case insensitive (RFC 9562, section 4).
func lookupID(id string) string {
	return strings.ToLower(id)
}
