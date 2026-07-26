package msmail

import (
	"fmt"

	"github.com/emersion/go-sasl"
)

// xoauth2Client 实现 Microsoft IMAP 的 SASL XOAUTH2。
type xoauth2Client struct {
	username string
	token    string
	done     bool
}

func newXOAuth2Client(username, accessToken string) sasl.Client {
	return &xoauth2Client{username: username, token: accessToken}
}

func (c *xoauth2Client) Start() (mech string, ir []byte, err error) {
	// user=<email>\x01auth=Bearer <token>\x01\x01
	ir = []byte(fmt.Sprintf("user=%s\x01auth=Bearer %s\x01\x01", c.username, c.token))
	c.done = true
	return "XOAUTH2", ir, nil
}

func (c *xoauth2Client) Next(challenge []byte) (response []byte, err error) {
	if c.done {
		return nil, fmt.Errorf("unexpected XOAUTH2 challenge")
	}
	return nil, nil
}
