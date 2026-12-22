package auth

import "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"

// access is who may call a procedure. The zero value is the strictest.
type access int

const (
	admin access = iota
	// signedIn needs any account.
	signedIn
	// unverified also allows an account whose email isn't verified yet.
	unverified
	// public needs no session.
	public
)

// policy is the access each procedure needs. Procedures missing from it are
// denied, and a test checks that every procedure is listed.
var policy = map[string]access{
	authv1connect.HealthServiceCheckProcedure: public,

	authv1connect.AuthServiceGetSessionProcedure:     public,
	authv1connect.AuthServiceLoginProcedure:          public,
	authv1connect.AuthServiceRegisterProcedure:       public,
	authv1connect.AuthServiceLogoutProcedure:         public,
	authv1connect.AuthServiceChangePasswordProcedure: signedIn,
	// Fixing a mistyped email has to work before it is verified.
	authv1connect.AuthServiceUpdateProfileProcedure:        unverified,
	authv1connect.AuthServiceSendVerificationCodeProcedure: unverified,
	authv1connect.AuthServiceVerifyEmailProcedure:          unverified,
	authv1connect.AuthServiceRequestPasswordResetProcedure: public,
	authv1connect.AuthServiceResetPasswordProcedure:        public,
	authv1connect.AuthServiceCheckResetCodeProcedure:       public,
	authv1connect.AuthServiceRequestSignInCodeProcedure:    public,
	authv1connect.AuthServiceSignInWithCodeProcedure:       public,

	authv1connect.SessionServiceListMySessionsProcedure:  signedIn,
	authv1connect.SessionServiceRevokeMySessionProcedure: signedIn,
	authv1connect.SessionServiceListSessionsProcedure:    admin,
	authv1connect.SessionServiceRevokeSessionProcedure:   admin,

	authv1connect.UserServiceListUsersProcedure:         admin,
	authv1connect.UserServiceUpdateUserProcedure:        admin,
	authv1connect.UserServiceSetUserPasswordProcedure:   admin,
	authv1connect.UserServiceDeleteUserProcedure:        admin,
	authv1connect.UserServiceSignOutUserProcedure:       admin,
	authv1connect.UserServiceMarkEmailVerifiedProcedure: admin,
	authv1connect.UserServiceDeactivateUserProcedure:    admin,
	authv1connect.UserServiceReactivateUserProcedure:    admin,
	authv1connect.UserServiceSendPasswordResetProcedure: admin,

	authv1connect.InviteServiceCheckInviteProcedure:         public,
	authv1connect.InviteServiceListInvitesProcedure:         admin,
	authv1connect.InviteServiceCreateInviteProcedure:        admin,
	authv1connect.InviteServiceRevokeInviteProcedure:        admin,
	authv1connect.InviteServiceListApprovedEmailsProcedure:  admin,
	authv1connect.InviteServiceAddApprovedEmailsProcedure:   admin,
	authv1connect.InviteServiceRemoveApprovedEmailProcedure: admin,

	authv1connect.AuditServiceListAuditLogProcedure:     admin,
	authv1connect.AuditServiceListAuditFiltersProcedure: admin,

	authv1connect.AdminServiceListSettingsProcedure:   admin,
	authv1connect.AdminServiceUpdateSettingsProcedure: admin,
	authv1connect.AdminServiceSendTestEmailProcedure:  admin,

	authv1connect.SettingsCheckServiceCheckSlackCredentialsProcedure: admin,
	authv1connect.SettingsCheckServiceStartSlackTestProcedure:        admin,
	authv1connect.SettingsCheckServiceGetSlackTestResultProcedure:    admin,
	authv1connect.SettingsCheckServiceListEmailPreviewsProcedure:     admin,
	authv1connect.SettingsCheckServiceSendEmailPreviewProcedure:      admin,

	authv1connect.DatabaseServiceGetDatabaseProcedure:       admin,
	authv1connect.DatabaseServiceListBackupsProcedure:       admin,
	authv1connect.DatabaseServiceCreateBackupProcedure:      admin,
	authv1connect.DatabaseServiceGetBackupDownloadProcedure: admin,
	authv1connect.DatabaseServiceDeleteBackupProcedure:      admin,
}
