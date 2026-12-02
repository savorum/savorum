package federation

// NativeLinkTicket lets one native entry link to the session that requested it.
type NativeLinkTicket struct {
	UserID, SessionID, Provider, Challenge string
}

// NativeLinkGrant is a provider identity that the linking app has not yet confirmed.
type NativeLinkGrant struct {
	UserID, SessionID, Provider, Challenge, RedirectURI string
	Subject, DisplayName, Email                         string
	Groups                                              []string
}
