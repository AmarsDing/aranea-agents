package data

import (
	"context"
	"strings"
	"testing"

	"aranea-agents/pkg/apierror"
)

type stubLLMGatewayCodec struct{}

func (stubLLMGatewayCodec) EncryptSecret(_ context.Context, plain string) (string, error) {
	return "cipher(" + plain + ")", nil
}

func (stubLLMGatewayCodec) DecryptSecret(_ context.Context, enc string) (string, error) {
	return strings.TrimSuffix(strings.TrimPrefix(enc, "cipher("), ")"), nil
}

func TestLLMGatewayStoreSealFailsClosedWithoutCodecOutsideDev(t *testing.T) {
	ctx := context.Background()
	st := &llmGatewayStore{codec: nil}

	for _, deployEnv := range []string{"", "staging", "prod", "production"} {
		t.Run("deploy_env="+deployEnv, func(t *testing.T) {
			t.Setenv("CI", "")
			t.Setenv("DEPLOY_ENV", deployEnv)
			if _, err := st.seal(ctx, "sk-live-secret"); err == nil {
				t.Fatalf("DEPLOY_ENV=%q without codec must fail closed", deployEnv)
			} else if ae, ok := apierror.From(err); !ok || ae.Code != apierror.CodeFailedPrecondition {
				t.Fatalf("expected FAILED_PRECONDITION, got %v", err)
			}
		})
	}

	t.Run("dev allows raw prefix fallback", func(t *testing.T) {
		t.Setenv("CI", "")
		t.Setenv("DEPLOY_ENV", "dev")
		sealed, err := st.seal(ctx, "sk-dev-secret")
		if err != nil {
			t.Fatalf("dev fallback failed: %v", err)
		}
		if sealed != llmgwRawPrefix+"sk-dev-secret" {
			t.Fatalf("sealed=%q, want raw prefix", sealed)
		}
	})

	t.Run("codec encrypts in production", func(t *testing.T) {
		t.Setenv("CI", "")
		t.Setenv("DEPLOY_ENV", "production")
		stEnc := &llmGatewayStore{codec: stubLLMGatewayCodec{}}
		sealed, err := stEnc.seal(ctx, "sk-prod-secret")
		if err != nil {
			t.Fatalf("encrypted seal failed: %v", err)
		}
		if !strings.HasPrefix(sealed, llmgwEncPrefix) {
			t.Fatalf("expected enc: prefix, got %q", sealed)
		}
		opened, err := stEnc.open(ctx, sealed)
		if err != nil || opened != "sk-prod-secret" {
			t.Fatalf("open=%q err=%v", opened, err)
		}
	})
}
