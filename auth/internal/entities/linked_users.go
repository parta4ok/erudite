package entities

type LinkedUsers struct {
	Student *User
	// Recipient is nil when the student has no mentor: no group or the linked
	// mentor no longer exists.
	Recipient *User
}
