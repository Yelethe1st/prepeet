package main

import (
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/platform/config"
)

/*
The mailer's transport, built from the configuration that decided it.

The plaintext decision is made once, in config, and it is environment
aware: local and preview run against Mailpit, which offers no STARTTLS,
so the send would otherwise be refused for carrying a magic link over an
unencrypted hop. A transport built without the decision is a decision
nobody gets: every local email fails and the log says the relay is at
fault rather than the wiring.

The other direction matters more. A production configuration that never
said plaintext was acceptable must not acquire it here, because the
refusal is the thing protecting the token in the message.
*/

func TestTheMailerCarriesThePlaintextDecision(t *testing.T) {
	local := mailerConfig(config.Config{
		Environment: config.EnvironmentLocal, SMTPAddress: "localhost:1025",
		EmailFrom: "noreply@prepeet.local", SMTPAllowPlaintext: true,
	})
	if !local.AllowPlaintext {
		t.Error("a local worker built a transport that refuses Mailpit: " +
			"every enqueued email fails and no verification link arrives")
	}
	if local.Address != "localhost:1025" || local.From != "noreply@prepeet.local" {
		t.Errorf("the endpoint and sender did not survive: %+v", local)
	}

	production := mailerConfig(config.Config{
		Environment: config.EnvironmentProduction, SMTPAddress: "relay.example:587",
		SMTPUsername: "user", SMTPPassword: "secret",
	})
	if production.AllowPlaintext {
		t.Error("a transport nobody authorised for plaintext acquired it: " +
			"a magic link would go over an unencrypted hop")
	}
	if production.Username != "user" || production.Password != "secret" {
		t.Error("the relay credential did not survive")
	}
}
