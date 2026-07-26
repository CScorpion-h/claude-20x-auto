package claude

import "fmt"

type BootstrapResp struct {
	Account *struct {
		UUID         string `json:"uuid"`
		EmailAddress string `json:"email_address"`
		Memberships  []struct {
			Organization struct {
				UUID string `json:"uuid"`
				Name string `json:"name"`
			} `json:"organization"`
		} `json:"memberships"`
	} `json:"account"`
}

// RefreshAccount 通过 bootstrap 填充 email / org / account uuid。
func (c *Client) RefreshAccount() error {
	if c.SessionKey == "" {
		return fmt.Errorf("缺少 sessionKey")
	}
	var out BootstrapResp
	path := "/edge-api/bootstrap?statsig_hashing_algorithm=djb2&growthbook_format=sdk&include_system_prompts=false"
	if err := c.doJSON("GET", path, nil, &out); err != nil {
		return err
	}
	if out.Account == nil {
		return fmt.Errorf("bootstrap 无账号信息，sessionKey 可能失效")
	}
	c.AccountUUID = out.Account.UUID
	c.Email = out.Account.EmailAddress
	if len(out.Account.Memberships) > 0 {
		c.OrgUUID = out.Account.Memberships[0].Organization.UUID
	}
	if c.OrgUUID == "" {
		return fmt.Errorf("未找到 organization uuid")
	}
	return nil
}

func (c *Client) EnsureOrg() error {
	if c.OrgUUID != "" && c.Email != "" {
		return nil
	}
	return c.RefreshAccount()
}
