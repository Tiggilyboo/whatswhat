package whatsmeowadapter

import "github.com/tiggilyboo/whatswhat/internal/ports"

// Contract guard: adapter must satisfy all view-facing backend ports.
var (
	_ ports.Client        = (*ClientAdapter)(nil)
	_ ports.SessionPort   = (*ClientAdapter)(nil)
	_ ports.ContactsPort  = (*ClientAdapter)(nil)
	_ ports.ProfilePort   = (*ClientAdapter)(nil)
	_ ports.QRPort        = (*ClientAdapter)(nil)
	_ ports.MessagingPort = (*ClientAdapter)(nil)
)
