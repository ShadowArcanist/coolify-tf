package tag_test

import (
	"testing"

	"github.com/coollabsio/coolify-terraform/internal/acctest"
	"github.com/coollabsio/coolify-terraform/internal/common"
	"github.com/coollabsio/coolify-terraform/internal/tag"
)

func TestTag_moveState(t *testing.T) {
	acctest.CheckMoveState(t, tag.NewTagResource(), common.CoolifyTerraformProvider, "coolify_tag", `{"uuid":"t1","name":"prod"}`,
		map[string]string{"uuid": "t1"})
}
