package auth

import (
	krillv1 "github.com/wauv/krill/api/gen/krill/v1"
	"github.com/wauv/krill/api/gen/krill/v1/krillv1connect"
)

const (
	// public procedures need no session, signedIn ones need any account, and
	// worker ones need the worker token. unverified ones also allow an account
	// whose email isn't verified yet.
	public     krillv1.Permission = -1
	worker     krillv1.Permission = -2
	unverified krillv1.Permission = -3
	signedIn                      = krillv1.Permission_PERMISSION_UNSPECIFIED

	label            = krillv1.Permission_PERMISSION_LABEL
	manageVideos     = krillv1.Permission_PERMISSION_MANAGE_VIDEOS
	manageLabelTypes = krillv1.Permission_PERMISSION_MANAGE_LABEL_TYPES
	manageExports    = krillv1.Permission_PERMISSION_MANAGE_EXPORTS
	manageUsers      = krillv1.Permission_PERMISSION_MANAGE_USERS
	reviewLabels     = krillv1.Permission_PERMISSION_REVIEW_LABELS
	manageSystem     = krillv1.Permission_PERMISSION_MANAGE_SYSTEM
)

// policy is the permission each procedure needs. Procedures missing from it
// are denied, and a test checks that every procedure is listed.
var policy = map[string]krillv1.Permission{
	krillv1connect.HealthServiceCheckProcedure: public,

	krillv1connect.AuthServiceGetSessionProcedure:     public,
	krillv1connect.AuthServiceLoginProcedure:          public,
	krillv1connect.AuthServiceRegisterProcedure:       public,
	krillv1connect.AuthServiceLogoutProcedure:         public,
	krillv1connect.AuthServiceChangePasswordProcedure: signedIn,
	// Fixing a mistyped email has to work before it is verified.
	krillv1connect.AuthServiceUpdateProfileProcedure:        unverified,
	krillv1connect.AuthServiceSendVerificationCodeProcedure: unverified,
	krillv1connect.AuthServiceVerifyEmailProcedure:          unverified,
	krillv1connect.AuthServiceRequestPasswordResetProcedure: public,
	krillv1connect.AuthServiceResetPasswordProcedure:        public,
	krillv1connect.AuthServiceCheckResetCodeProcedure:       public,
	krillv1connect.AuthServiceRequestSignInCodeProcedure:    public,
	krillv1connect.AuthServiceSignInWithCodeProcedure:       public,

	krillv1connect.VideoServiceListVideosProcedure:  label,
	krillv1connect.VideoServiceGetVideoProcedure:    label,
	krillv1connect.VideoServiceCreateVideoProcedure: manageVideos,
	krillv1connect.VideoServiceStartIngestProcedure: manageVideos,
	krillv1connect.VideoServiceUpdateVideoProcedure: manageVideos,
	krillv1connect.VideoServiceDeleteVideoProcedure: manageVideos,

	krillv1connect.ClipServiceGetClipProcedure:    label,
	krillv1connect.ClipServiceDeleteClipProcedure: manageVideos,
	krillv1connect.ClipServiceEmbedClipProcedure:  label,

	krillv1connect.DepthServiceGetDepthProcedure: label,

	krillv1connect.QueueServiceGetQueueProcedure:      label,
	krillv1connect.QueueServiceClaimNextClipProcedure: label,
	krillv1connect.QueueServiceTakeClipProcedure:      label,

	krillv1connect.LabelServiceListLabelTypesProcedure:           label,
	krillv1connect.LabelServiceCreateLabelTypeProcedure:          manageLabelTypes,
	krillv1connect.LabelServiceUpdateLabelTypeProcedure:          manageLabelTypes,
	krillv1connect.LabelServiceDeleteLabelTypeProcedure:          manageLabelTypes,
	krillv1connect.LabelServiceReorderLabelTypesProcedure:        manageLabelTypes,
	krillv1connect.LabelServiceCreateLabelExampleUploadProcedure: manageLabelTypes,
	krillv1connect.LabelServiceAddLabelExampleProcedure:          manageLabelTypes,
	krillv1connect.LabelServiceDeleteLabelExampleProcedure:       manageLabelTypes,
	krillv1connect.LabelServiceSetLabelReferenceProcedure:        manageLabelTypes,
	krillv1connect.LabelServiceFitRotationsProcedure:             manageLabelTypes,
	krillv1connect.LabelServiceFitKeypointsProcedure:             manageLabelTypes,
	krillv1connect.LabelServicePreviewMergeLabelTypesProcedure:   manageLabelTypes,
	krillv1connect.LabelServiceMergeLabelTypesProcedure:          manageLabelTypes,
	// Keypoint checks are on the admin panel's pipeline pages.
	krillv1connect.LabelServiceCheckKeypointsProcedure:     manageSystem,
	krillv1connect.LabelServiceListKeypointChecksProcedure: manageSystem,

	krillv1connect.AnnotationServiceCreateTrackProcedure:       label,
	krillv1connect.AnnotationServiceUpdateTrackProcedure:       label,
	krillv1connect.AnnotationServiceDeleteTrackProcedure:       label,
	krillv1connect.AnnotationServiceSetBoxProcedure:            label,
	krillv1connect.AnnotationServiceDeleteBoxProcedure:         label,
	krillv1connect.AnnotationServiceCopyBoxesProcedure:         label,
	krillv1connect.AnnotationServiceSetFrameStatusProcedure:    label,
	krillv1connect.AnnotationServiceTrackObjectProcedure:       label,
	krillv1connect.AnnotationServiceListTracksByTypeProcedure:  label,
	krillv1connect.AnnotationServiceSearchExemplarProcedure:    label,
	krillv1connect.AnnotationServiceGetExemplarSearchProcedure: label,

	krillv1connect.WorkerServiceNextTaskProcedure:        worker,
	krillv1connect.WorkerServiceReportTrackProcedure:     worker,
	krillv1connect.WorkerServiceReportExemplarsProcedure: worker,
	krillv1connect.WorkerServiceReportEmbedProcedure:     worker,
	krillv1connect.WorkerServiceReportDepthProcedure:     worker,
	krillv1connect.WorkerServiceReportOrientProcedure:    worker,
	krillv1connect.WorkerServiceReportStereoProcedure:    worker,
	krillv1connect.WorkerServiceFailTaskProcedure:        worker,
	krillv1connect.WorkerServiceHeartbeatProcedure:       worker,

	krillv1connect.GoldServiceSetGoldFrameProcedure:    reviewLabels,
	krillv1connect.GoldServiceGetGoldCheckProcedure:    label,
	krillv1connect.GoldServiceSubmitGoldCheckProcedure: label,
	krillv1connect.GoldServiceGetGoldStatsProcedure:    reviewLabels,
	// Labelers may see their own attempts. The handlers check the rest.
	krillv1connect.GoldServiceGetGoldAttemptProcedure:   label,
	krillv1connect.GoldServiceListGoldAttemptsProcedure: label,

	krillv1connect.ReviewServiceFlagFrameProcedure:     label,
	krillv1connect.ReviewServiceListReviewsProcedure:   reviewLabels,
	krillv1connect.ReviewServiceCountReviewsProcedure:  reviewLabels,
	krillv1connect.ReviewServiceResolveReviewProcedure: reviewLabels,

	krillv1connect.StatsServiceGetLeaderboardProcedure: label,
	krillv1connect.StatsServiceGetProfileProcedure:     label,
	krillv1connect.StatsServiceGetDriftStatsProcedure:  label,

	krillv1connect.ExportServicePreviewExportProcedure:       manageExports,
	krillv1connect.ExportServiceCreateExportProcedure:        manageExports,
	krillv1connect.ExportServiceListExportsProcedure:         manageExports,
	krillv1connect.ExportServiceDeleteExportProcedure:        manageExports,
	krillv1connect.ExportServicePreviewAugmentationProcedure: manageExports,

	krillv1connect.UserServiceListUsersProcedure:         manageUsers,
	krillv1connect.UserServiceUpdateUserProcedure:        manageUsers,
	krillv1connect.UserServiceSetUserPasswordProcedure:   manageUsers,
	krillv1connect.UserServiceDeleteUserProcedure:        manageUsers,
	krillv1connect.UserServiceSignOutUserProcedure:       manageUsers,
	krillv1connect.UserServiceMarkEmailVerifiedProcedure: manageUsers,

	krillv1connect.AdminServiceGetStatusProcedure:      manageSystem,
	krillv1connect.AdminServiceListSettingsProcedure:   manageSystem,
	krillv1connect.AdminServiceUpdateSettingsProcedure: manageSystem,
	krillv1connect.AdminServiceSendTestEmailProcedure:  manageSystem,
	krillv1connect.AdminServiceGetComputeProcedure:     manageSystem,

	krillv1connect.AuditServiceListAuditLogProcedure:     manageSystem,
	krillv1connect.AuditServiceListAuditFiltersProcedure: manageSystem,

	krillv1connect.SettingsCheckServiceCheckSlackCredentialsProcedure: manageSystem,
	krillv1connect.SettingsCheckServiceStartSlackTestProcedure:        manageSystem,
	krillv1connect.SettingsCheckServiceGetSlackTestResultProcedure:    manageSystem,
	krillv1connect.SettingsCheckServiceListEmailPreviewsProcedure:     manageSystem,
	krillv1connect.SettingsCheckServiceSendEmailPreviewProcedure:      manageSystem,

	krillv1connect.InsightServiceGetLabelerStatsProcedure:   manageSystem,
	krillv1connect.InsightServiceGetLabelerTrendProcedure:   manageSystem,
	krillv1connect.InsightServiceGetCoverageProcedure:       manageSystem,
	krillv1connect.InsightServiceListStuckClipsProcedure:    manageSystem,
	krillv1connect.InsightServiceReleaseStuckClipsProcedure: manageSystem,

	krillv1connect.UserServiceDeactivateUserProcedure:    manageUsers,
	krillv1connect.UserServiceReactivateUserProcedure:    manageUsers,
	krillv1connect.UserServiceSendPasswordResetProcedure: manageUsers,
	krillv1connect.UserServicePreviewMergeUsersProcedure: manageUsers,
	krillv1connect.UserServiceMergeUsersProcedure:        manageUsers,

	krillv1connect.SessionServiceListSessionsProcedure:    manageUsers,
	krillv1connect.SessionServiceRevokeSessionProcedure:   manageUsers,
	krillv1connect.SessionServiceListMySessionsProcedure:  signedIn,
	krillv1connect.SessionServiceRevokeMySessionProcedure: signedIn,

	krillv1connect.InviteServiceListInvitesProcedure:         manageUsers,
	krillv1connect.InviteServiceCreateInviteProcedure:        manageUsers,
	krillv1connect.InviteServiceRevokeInviteProcedure:        manageUsers,
	krillv1connect.InviteServiceListApprovedEmailsProcedure:  manageUsers,
	krillv1connect.InviteServiceAddApprovedEmailsProcedure:   manageUsers,
	krillv1connect.InviteServiceRemoveApprovedEmailProcedure: manageUsers,
	krillv1connect.InviteServiceCheckInviteProcedure:         public,

	krillv1connect.ComputeServiceListJobsProcedure:          manageSystem,
	krillv1connect.ComputeServiceRetryJobProcedure:          manageSystem,
	krillv1connect.ComputeServiceCancelJobProcedure:         manageSystem,
	krillv1connect.ComputeServiceSetJobPriorityProcedure:    manageSystem,
	krillv1connect.ComputeServiceControlWorkerProcedure:     manageSystem,
	krillv1connect.ComputeServiceListWorkerTokensProcedure:  manageSystem,
	krillv1connect.ComputeServiceCreateWorkerTokenProcedure: manageSystem,
	krillv1connect.ComputeServiceRevokeWorkerTokenProcedure: manageSystem,

	krillv1connect.StorageServiceGetStorageReportProcedure: manageSystem,
	krillv1connect.StorageServiceScanStorageProcedure:      manageSystem,
	krillv1connect.StorageServiceCleanUpStorageProcedure:   manageSystem,

	krillv1connect.DatabaseServiceGetDatabaseProcedure:       manageSystem,
	krillv1connect.DatabaseServiceListBackupsProcedure:       manageSystem,
	krillv1connect.DatabaseServiceCreateBackupProcedure:      manageSystem,
	krillv1connect.DatabaseServiceGetBackupDownloadProcedure: manageSystem,
	krillv1connect.DatabaseServiceDeleteBackupProcedure:      manageSystem,

	// Logs include emailed codes in development and whatever else the API
	// logs, so only admins see them.
	krillv1connect.LogServiceListLogSourcesProcedure: manageSystem,
	krillv1connect.LogServiceListLogsProcedure:       manageSystem,

	krillv1connect.ContentServiceListTrashProcedure: manageSystem,
	// Whoever can trash a video or clip can undo it.
	krillv1connect.ContentServiceRestoreTrashProcedure:               manageVideos,
	krillv1connect.ContentServicePurgeTrashProcedure:                 manageSystem,
	krillv1connect.ContentServiceEmptyTrashProcedure:                 manageSystem,
	krillv1connect.ContentServiceListContentVideosProcedure:          manageSystem,
	krillv1connect.ContentServiceListContentClipsProcedure:           manageSystem,
	krillv1connect.ContentServicePreviewReextractProcedure:           manageSystem,
	krillv1connect.ContentServiceReextractVideosProcedure:            manageSystem,
	krillv1connect.ContentServiceRegenerateEmbeddingsProcedure:       manageSystem,
	krillv1connect.ContentServicePreviewRecorrectProcedure:           manageSystem,
	krillv1connect.ContentServiceRecorrectVideosProcedure:            manageSystem,
	krillv1connect.ContentServicePreviewDeleteEmbeddingsProcedure:    manageSystem,
	krillv1connect.ContentServiceDeleteEmbeddingsProcedure:           manageSystem,
	krillv1connect.ContentServicePreviewDeleteOldEmbeddingsProcedure: manageSystem,
	krillv1connect.ContentServiceDeleteOldEmbeddingsProcedure:        manageSystem,
	krillv1connect.ContentServiceReassignClipsProcedure:              manageSystem,
	krillv1connect.ContentServiceListContentJobsProcedure:            manageSystem,

	krillv1connect.ExportServiceGetExportDefaultsProcedure: manageExports,

	// Picking a run to try on a clip needs the list.
	krillv1connect.PipelineServiceListTrainingRunsProcedure:        reviewLabels,
	krillv1connect.PipelineServiceGetTrainingRunProcedure:          manageSystem,
	krillv1connect.PipelineServiceStartTrainingProcedure:           manageSystem,
	krillv1connect.PipelineServiceCancelTrainingProcedure:          manageSystem,
	krillv1connect.PipelineServicePinModelProcedure:                manageSystem,
	krillv1connect.PipelineServiceListPrelabelRunsProcedure:        manageSystem,
	krillv1connect.PipelineServiceStartPrelabelProcedure:           manageSystem,
	krillv1connect.PipelineServiceCancelPrelabelProcedure:          manageSystem,
	krillv1connect.PipelineServiceListPrelabelersProcedure:         manageSystem,
	krillv1connect.PipelineServiceUpdatePrelabelerProcedure:        manageSystem,
	krillv1connect.PipelineServicePreviewPrelabelerProcedure:       manageSystem,
	krillv1connect.PipelineServiceStartModelTrialProcedure:         reviewLabels,
	krillv1connect.PipelineServiceGetModelTrialProcedure:           label,
	krillv1connect.PipelineServiceListModelTrialsProcedure:         label,
	krillv1connect.PipelineServiceCancelModelTrialProcedure:        reviewLabels,
	krillv1connect.PipelineServiceListModelTrialErrorsProcedure:    label,
	krillv1connect.PipelineServiceListModelTrialDistancesProcedure: label,
	krillv1connect.PipelineServiceCreateModelUploadProcedure:       manageSystem,
	krillv1connect.PipelineServiceAddModelProcedure:                manageSystem,

	krillv1connect.DistractorServiceListDistractorsProcedure:   manageSystem,
	krillv1connect.DistractorServiceCreateDistractorProcedure:  manageSystem,
	krillv1connect.DistractorServiceProcessDistractorProcedure: manageSystem,
	krillv1connect.DistractorServiceDeleteDistractorsProcedure: manageSystem,

	krillv1connect.CameraServiceListCameraProfilesProcedure: manageSystem,
	krillv1connect.CameraServiceSaveCameraProfileProcedure:  manageSystem,

	krillv1connect.PipelineWorkerServiceRegisterPrelabelersProcedure: worker,
	krillv1connect.PipelineWorkerServiceCheckInProcedure:             worker,
	krillv1connect.PipelineWorkerServiceReportTrainProgressProcedure: worker,
	krillv1connect.PipelineWorkerServiceFinishTrainProcedure:         worker,
	krillv1connect.PipelineWorkerServiceReportPrelabelsProcedure:     worker,
	krillv1connect.PipelineWorkerServiceReportPreviewProcedure:       worker,
	krillv1connect.PipelineWorkerServiceFinishInspectProcedure:       worker,
}
