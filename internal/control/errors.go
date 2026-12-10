package control

import (
	"errors"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Domain is the google.rpc.ErrorInfo domain of every control-plane error.
const Domain = "reproservice"

// Reasons carried in google.rpc.ErrorInfo. They are the same strings as the REST error
// envelope's "code" where both exist, so logs read the same on both planes.
const (
	ReasonStandBusy    = "STAND_BUSY"     // another run is active in the proxy
	ReasonRunEnded     = "RUN_ENDED"      // the run was terminated and cannot be re-activated
	ReasonNotActiveRun = "NOT_ACTIVE_RUN" // settle/finish for a run that is not active
	ReasonRunFinalized = "RUN_FINALIZED"  // event for a run whose journal is closed
	ReasonRunNotFound  = "RUN_NOT_FOUND"  // event for an unknown run
)

// Error builds a gRPC status error with code, message and an ErrorInfo carrying reason.
func Error(code codes.Code, reason, message string) error {
	st := status.New(code, message)
	if withInfo, err := st.WithDetails(&errdetails.ErrorInfo{Reason: reason, Domain: Domain}); err == nil {
		st = withInfo
	}
	return st.Err()
}

// Reason returns the ErrorInfo reason of a gRPC error, or "" if it has none.
func Reason(err error) string {
	var se interface{ GRPCStatus() *status.Status }
	if !errors.As(err, &se) {
		return ""
	}
	for _, d := range se.GRPCStatus().Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok && info.GetDomain() == Domain {
			return info.GetReason()
		}
	}
	return ""
}
