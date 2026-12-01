package grpcserver

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"example.com/finance-services/ledger"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestRPCError(t *testing.T) {
	tests := []struct {
		err  error
		code codes.Code
	}{
		{&ledger.ValidationError{Err: errors.New("bad date")}, codes.InvalidArgument},
		{ledger.ErrInvalidPeriod, codes.InvalidArgument},
		{fmt.Errorf("save: %w", ledger.ErrBudgetExceeded), codes.FailedPrecondition},
		{fmt.Errorf("read: %w", context.DeadlineExceeded), codes.DeadlineExceeded},
		{context.Canceled, codes.Canceled},
		{errors.New("private database error"), codes.Internal},
	}

	for _, tc := range tests {
		st := status.Convert(rpcError(context.Background(), tc.err))

		if st.Code() != tc.code {
			t.Errorf("%v: got %s, want %s", tc.err, st.Code(), tc.code)
		}

		if tc.code == codes.Internal && st.Message() != "internal server error" {
			t.Errorf("unexpected public message: %q", st.Message())
		}
	}
}
