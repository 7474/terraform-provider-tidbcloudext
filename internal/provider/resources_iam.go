package provider

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/7474/terraform-provider-tidbcloudext/internal/apispec"
)

func iamResources() []*resourceDefinition {
	return []*resourceDefinition{
		{
			name:        "api_key",
			description: "Manages an API key of an organization or project.\n\n~> The secret key is stored in the state. Protect the state accordingly.",
			service:     apispec.IAM,
			ids:         []string{"access_key"},
			create:      post("/apikeys"),
			read:        get("/apikeys/{accessKey}"), update: patch("/apikeys/{accessKey}"), delete: remove("/apikeys/{accessKey}"),
		},
		{
			name:        "member",
			description: "Manages a member of an organization and the roles of the member. Creating this resource sends an invitation by email, and destroying it removes the member from the organization.",
			service:     apispec.IAM,
			ids:         []string{"user_id"},
			create:      post("/members"),
			read:        get("/members"), readList: "users", readFilter: map[string]string{"email": "email"}, idField: "userId",
			update: patch("/members/{user_id}"), delete: remove("/members/{user_id}"),
			adjust: func(as attributes) attributes {
				email := as.get("email")
				email.require()
				email.Description = "The email address of the member."
				for _, name := range []string{"org_role", "project_roles", "instance_roles"} {
					as.get(name).get("rbac_role").require()
				}
				as.get("project_roles").get("scope_id").require()
				as.get("instance_roles").get("scope_id").require()
				return as.without("emails")
			},
			customCreate: inviteMember,
			normalize: func(response, prior object) object {
				// Another case of the letters must not remove and invite the member.
				if email, ok := prior["email"].(string); ok && strings.EqualFold(email, stringify(response["email"])) {
					response["email"] = email
				}
				return response
			},
		},
	}
}

func inviteMember(ctx context.Context, c *resourceCall, body object) (object, error) {
	email := c.config["email"]
	body["emails"] = []any{email}
	response, err := c.call(ctx, c.definition.create, body)
	if err != nil {
		return nil, err
	}
	users, _ := response["users"].([]any)
	for _, element := range users {
		if user, ok := element.(object); ok && stringify(user["userId"]) != "" {
			return object{"userId": user["userId"], "email": email}, nil
		}
	}
	if message := stringify(response["message"]); message != "" {
		return nil, errors.New(message)
	}
	return nil, fmt.Errorf("the API did not return the ID of the member %s", email)
}
