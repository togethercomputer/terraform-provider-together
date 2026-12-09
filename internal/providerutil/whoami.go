package providerutil

import (
	"fmt"

	"github.com/togethercomputer/together-go"
)

// ProjectIDFromWhoami extracts the project id from a Together whoami response.
// Project-scoped credentials (project API keys and user org+project JWTs) carry
// a project. Org/user credentials without a project return an error so callers
// can require an explicit provider project_id / TOGETHER_PROJECT_ID override.
func ProjectIDFromWhoami(res *together.WhoamiResponseUnion) (string, error) {
	if res == nil {
		return "", fmt.Errorf("whoami returned no identity")
	}

	switch v := res.AsAny().(type) {
	case together.WhoamiProjectAPIKey:
		if v.Project.ID == "" {
			return "", fmt.Errorf("whoami project_api_key response missing project.id")
		}
		return v.Project.ID, nil
	case together.WhoamiUserOrgProjectJwt:
		if v.Project.ID == "" {
			return "", fmt.Errorf("whoami user_org_project_jwt response missing project.id")
		}
		return v.Project.ID, nil
	case together.WhoamiOrgAPIKey, together.WhoamiUserJwt, together.WhoamiUserOrgJwt:
		typ := res.Type
		if typ == "" {
			typ = fmt.Sprintf("%T", v)
		}
		return "", fmt.Errorf("credential type %q is not project-scoped; set provider project_id or TOGETHER_PROJECT_ID", typ)
	default:
		// Fall back to the flattened union field when type discrimination fails
		// but the payload still carried a project (e.g. partial/raw responses in tests).
		if res.Project.ID != "" {
			return res.Project.ID, nil
		}
		typ := res.Type
		if typ == "" {
			typ = "unknown"
		}
		return "", fmt.Errorf("whoami response did not include a project id (type %q); set provider project_id or TOGETHER_PROJECT_ID", typ)
	}
}
