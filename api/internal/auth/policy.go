package auth

import "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"

// access is who may call a procedure. The zero value is the strictest.
type access int

const (
	// recentAdmin needs an admin who proved who they are in the last few minutes.
	recentAdmin access = iota
	admin
	// signedIn needs any account.
	signedIn
	// unverified also allows an account whose email isn't verified yet.
	unverified
	// public needs no session.
	public
)

// policies is the access each procedure needs on each site. Procedures missing
// from a site's are denied there, and a test checks that every procedure is on
// one.
var policies = map[Site]map[string]access{
	SignInSite: {
		authv1connect.HealthServiceCheckProcedure: public,

		authv1connect.AuthServiceGetSessionProcedure:           public,
		authv1connect.AuthServiceGetWaitingAppProcedure:        public,
		authv1connect.AuthServiceLoginProcedure:                public,
		authv1connect.AuthServiceRegisterProcedure:             public,
		authv1connect.AuthServiceLogoutProcedure:               public,
		authv1connect.AuthServiceRequestPasswordResetProcedure: public,
		authv1connect.AuthServiceResetPasswordProcedure:        public,
		authv1connect.AuthServiceCheckResetCodeProcedure:       public,
		authv1connect.AuthServiceRequestSignInCodeProcedure:    public,
		authv1connect.AuthServiceSignInWithCodeProcedure:       public,
		authv1connect.InviteServiceCheckInviteProcedure:        public,

		authv1connect.PasskeyServiceStartPasskeySignInProcedure:  public,
		authv1connect.PasskeyServiceFinishPasskeySignInProcedure: public,
		authv1connect.PasskeyServiceStartPasskeySetupProcedure:   signedIn,
		authv1connect.PasskeyServiceFinishPasskeySetupProcedure:  signedIn,

		// Only served on localhost. See config.TestAccounts.
		authv1connect.TestAccountServiceListTestRolesProcedure:       public,
		authv1connect.TestAccountServiceSignInAsTestAccountProcedure: public,

		// Fixing a mistyped email has to work before it is verified.
		authv1connect.AuthServiceUpdateProfileProcedure:        unverified,
		authv1connect.AuthServiceSendVerificationCodeProcedure: unverified,
		authv1connect.AuthServiceVerifyEmailProcedure:          unverified,
	},
	AccountSite: {
		authv1connect.HealthServiceCheckProcedure: public,

		authv1connect.AuthServiceGetSessionProcedure:           public,
		authv1connect.AuthServiceLogoutProcedure:               public,
		authv1connect.AuthServiceUpdateProfileProcedure:        unverified,
		authv1connect.AuthServiceSendVerificationCodeProcedure: unverified,
		authv1connect.AuthServiceVerifyEmailProcedure:          unverified,
		authv1connect.AuthServiceChangePasswordProcedure:       signedIn,
		authv1connect.AuthServiceConfirmPasswordProcedure:      signedIn,
		authv1connect.AppServiceListMyAppsProcedure:            signedIn,
		authv1connect.SessionServiceListMySessionsProcedure:    signedIn,
		authv1connect.SessionServiceRevokeMySessionProcedure:   signedIn,
		authv1connect.PasskeyServiceListMyPasskeysProcedure:    signedIn,
		authv1connect.PasskeyServiceRemoveMyPasskeyProcedure:   signedIn,

		authv1connect.PreferenceServiceListMyPreferencesProcedure: signedIn,
		authv1connect.PreferenceServiceSetMyPreferenceProcedure:   signedIn,

		authv1connect.SessionServiceListSessionsProcedure:  admin,
		authv1connect.SessionServiceRevokeSessionProcedure: recentAdmin,

		authv1connect.UserServiceListUsersProcedure:         admin,
		authv1connect.UserServiceSetUserPasswordProcedure:   recentAdmin,
		authv1connect.UserServiceDeleteUserProcedure:        recentAdmin,
		authv1connect.UserServiceSignOutUserProcedure:       recentAdmin,
		authv1connect.UserServiceMarkEmailVerifiedProcedure: recentAdmin,
		authv1connect.UserServiceDeactivateUserProcedure:    recentAdmin,
		authv1connect.UserServiceReactivateUserProcedure:    recentAdmin,
		authv1connect.UserServiceSendPasswordResetProcedure: recentAdmin,
		authv1connect.UserServiceListUserPasskeysProcedure:  admin,
		authv1connect.UserServiceRemoveUserPasskeyProcedure: recentAdmin,

		authv1connect.AppServiceListAppsProcedure:        admin,
		authv1connect.AppServiceGetAppProcedure:          admin,
		authv1connect.AppServiceCreateAppProcedure:       recentAdmin,
		authv1connect.AppServiceUpdateAppProcedure:       recentAdmin,
		authv1connect.AppServiceDeleteAppProcedure:       recentAdmin,
		authv1connect.AppServiceSetAppOpenProcedure:      recentAdmin,
		authv1connect.AppServiceSetAppRolesProcedure:     recentAdmin,
		authv1connect.AppServiceCreateAppSecretProcedure: recentAdmin,
		authv1connect.AppServiceDeleteAppSecretProcedure: recentAdmin,

		authv1connect.GroupServiceListGroupsProcedure:        admin,
		authv1connect.GroupServiceGetGroupProcedure:          admin,
		authv1connect.GroupServiceCreateGroupProcedure:       recentAdmin,
		authv1connect.GroupServiceUpdateGroupProcedure:       recentAdmin,
		authv1connect.GroupServiceDeleteGroupProcedure:       recentAdmin,
		authv1connect.GroupServiceAddGroupMembersProcedure:   recentAdmin,
		authv1connect.GroupServiceRemoveGroupMemberProcedure: recentAdmin,

		authv1connect.AttributeServiceListAttributesProcedure:    admin,
		authv1connect.AttributeServiceCreateAttributeProcedure:   recentAdmin,
		authv1connect.AttributeServiceUpdateAttributeProcedure:   recentAdmin,
		authv1connect.AttributeServiceDeleteAttributeProcedure:   recentAdmin,
		authv1connect.AttributeServiceSetUserAttributesProcedure: recentAdmin,

		authv1connect.AccessServiceListUserAccessProcedure: admin,
		authv1connect.AccessServiceListAppAccessProcedure:  admin,
		authv1connect.AccessServiceSetUserAccessProcedure:  recentAdmin,
		authv1connect.AccessServiceSetGroupAccessProcedure: recentAdmin,

		authv1connect.InviteServiceListInvitesProcedure:         admin,
		authv1connect.InviteServiceCreateInviteProcedure:        recentAdmin,
		authv1connect.InviteServiceRevokeInviteProcedure:        recentAdmin,
		authv1connect.InviteServiceListApprovedEmailsProcedure:  admin,
		authv1connect.InviteServiceAddApprovedEmailsProcedure:   recentAdmin,
		authv1connect.InviteServiceRemoveApprovedEmailProcedure: recentAdmin,

		authv1connect.AuditServiceListAuditLogProcedure:     admin,
		authv1connect.AuditServiceListAuditFiltersProcedure: admin,

		authv1connect.AdminServiceListSettingsProcedure:   admin,
		authv1connect.AdminServiceUpdateSettingsProcedure: recentAdmin,
		authv1connect.AdminServiceSendTestEmailProcedure:  recentAdmin,

		authv1connect.SettingsCheckServiceCheckSlackCredentialsProcedure: recentAdmin,
		authv1connect.SettingsCheckServiceStartSlackTestProcedure:        recentAdmin,
		authv1connect.SettingsCheckServiceGetSlackTestResultProcedure:    admin,
		authv1connect.SettingsCheckServiceListEmailPreviewsProcedure:     admin,
		authv1connect.SettingsCheckServiceSendEmailPreviewProcedure:      recentAdmin,

		authv1connect.SigningKeyServiceListSigningKeysProcedure:    admin,
		authv1connect.SigningKeyServiceReplaceSigningKeysProcedure: recentAdmin,

		authv1connect.DatabaseServiceGetDatabaseProcedure:       admin,
		authv1connect.DatabaseServiceListBackupsProcedure:       admin,
		authv1connect.DatabaseServiceCreateBackupProcedure:      recentAdmin,
		authv1connect.DatabaseServiceGetBackupDownloadProcedure: recentAdmin,
		authv1connect.DatabaseServiceDeleteBackupProcedure:      recentAdmin,
	},
}
