package tag_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/common"
	"github.com/coollabsio/terraform-provider-coolify/internal/tag"
)

func TestTag_moveState(t *testing.T) {
	acctest.CheckMoveState(t, tag.NewTagResource(), common.CoolifyTerraformProvider, "coolify_tag", `{"uuid":"t1","name":"prod"}`,
		map[string]string{"uuid": "t1"})
}
