package ingress

import (
	"strings"

	"github.com/kongken/mono/pkg/proto/bff/billing/v1/bffbillingv1connect"
	"github.com/kongken/mono/pkg/proto/bff/flight/v1/bffflightv1connect"
	"github.com/kongken/mono/pkg/proto/bff/mail/v1/bffmailv1connect"
	"github.com/kongken/mono/pkg/proto/bff/metro/v1/bffmetrov1connect"
	bfftripmapv1connect "github.com/kongken/mono/pkg/proto/bff/tripmap/v1/bfftripmapv1connect"
	"github.com/kongken/mono/pkg/proto/bff/v1/bffv1connect"
)

// readOnlyProcedures are browser RPCs that must not require CSRF/Origin checks.
// All other bff.* procedures are state-changing or session-establishing writes.
var readOnlyProcedures = map[string]bool{
	bffflightv1connect.AirportServiceGetAirportProcedure:   true,
	bffflightv1connect.AirportServiceListAirportsProcedure: true,
	bffflightv1connect.AirlineServiceGetAirlineProcedure:   true,
	bffflightv1connect.AirlineServiceListAirlinesProcedure: true,

	bffflightv1connect.AirportDirectoryServiceGetDirectoryInfoProcedure:        true,
	bffflightv1connect.AirportDirectoryServiceSearchDirectoryAirportsProcedure: true,
	bffflightv1connect.AirportDirectoryServiceGetDirectoryAirportProcedure:     true,

	bffv1connect.ExternalAuthServiceGetExternalFlowProcedure: true,
	bfftripmapv1connect.StatusServiceGetStatusProcedure:      true,

	bffv1connect.AuthServiceMeProcedure:                          true,
	bffv1connect.AuthServiceListSessionsProcedure:                true,
	bffv1connect.AuthServiceGetAccountDeletionProcedure:          true,
	bffv1connect.AuthServiceIssueCSRFTokenProcedure:              true,
	bffv1connect.AuthServiceResolveNavigationProcedure:           true,
	bffv1connect.IdentityServiceGetIdentityCapabilitiesProcedure: true,
	bffv1connect.IdentityServiceGetIdentityOperationProcedure:    true,

	bffv1connect.AccessTokenServiceListAccessTokensProcedure: true,

	// User management reads: nothing is changed, so no CSRF token is needed. They are
	// not exempt from the admin perimeter, which demands the console's exact Origin.
	bffv1connect.UserAdminServiceListUsersProcedure: true,
	bffv1connect.UserAdminServiceGetUserProcedure:   true,
	// The account audit is a read too: same perimeter, session age and role, no CSRF.
	bffv1connect.UserAdminServiceListSecurityAuditProcedure: true,

	bfftripmapv1connect.FootprintServiceGetChangesProcedure:    true,
	bfftripmapv1connect.FootprintServiceGetFootprintsProcedure: true,

	bfftripmapv1connect.SnapshotServiceListSnapshotsProcedure: true,
	bfftripmapv1connect.SnapshotServiceGetSnapshotProcedure:   true,

	bfftripmapv1connect.NotificationServiceGetNotificationSettingsProcedure: true,

	bfftripmapv1connect.FriendServiceGetCollaborationOverviewProcedure: true,
	bfftripmapv1connect.FriendServiceGetFriendFootprintsProcedure:      true,

	bfftripmapv1connect.SharedTripServiceListSharedTripMediaProcedure: true,
	bfftripmapv1connect.SharedTripServiceReadSharedTripMediaProcedure: true,

	bfftripmapv1connect.ItineraryServiceListItinerariesProcedure: true,
	bfftripmapv1connect.ItineraryServiceGetItineraryProcedure:    true,

	bfftripmapv1connect.MediaServiceListMediaProcedure: true,
	bfftripmapv1connect.MediaServiceReadMediaProcedure: true,

	bfftripmapv1connect.ShareServiceGetShareProcedure:     true,
	bfftripmapv1connect.ShareServicePreviewShareProcedure: true,

	bfftripmapv1connect.ReportServiceGetReportProcedure:   true,
	bfftripmapv1connect.SearchServiceSearchNotesProcedure: true,

	bfftripmapv1connect.RegionServiceGetRegionIndexProcedure:       true,
	bfftripmapv1connect.RegionServicePreviewRegionUpgradeProcedure: true,

	// The world document read; ReplaceWorld is not listed, so it needs Origin and CSRF like
	// every footprint write.
	bfftripmapv1connect.WorldServiceGetWorldProcedure: true,

	bffmetrov1connect.CatalogServiceListCitiesProcedure:             true,
	bffmetrov1connect.CatalogServiceGetCityProcedure:                true,
	bffmetrov1connect.CatalogServiceListLinesProcedure:              true,
	bffmetrov1connect.CatalogServiceListRollingStockTopicsProcedure: true,
	bffmetrov1connect.CatalogServiceGetRollingStockTopicProcedure:   true,

	bffmetrov1connect.RiderServiceGetPublicProfileProcedure: true,
	bffmetrov1connect.RiderServiceGetMyProfileProcedure:     true,
	bffmetrov1connect.RiderServiceListMyLinesProcedure:      true,

	bffmailv1connect.MailboxServiceListMailboxesProcedure: true,
	bffmailv1connect.MailboxServiceGetMailboxProcedure:    true,

	bffmailv1connect.MailboxServiceListAliasesProcedure:      true,
	bffmailv1connect.MailboxServiceGetForwardingProcedure:    true,
	bffmailv1connect.MailboxServiceGetVacationProcedure:      true,
	bffmailv1connect.MailboxServiceGetTwoStepStatusProcedure: true,
	bffmailv1connect.MailboxServiceListAppTokensProcedure:    true,
	bffmailv1connect.MailboxServiceGetStorageUsageProcedure:  true,

	// Reading mail changes nothing, not even the unread mark.
	bffmailv1connect.MessageServiceListLabelsProcedure:  true,
	bffmailv1connect.MessageServiceListThreadsProcedure: true,
	bffmailv1connect.MessageServiceGetThreadProcedure:   true,

	bffmailv1connect.DomainServiceListDomainsProcedure:         true,
	bffmailv1connect.DomainServiceGetDomainProcedure:           true,
	bffmailv1connect.DomainServiceListDomainMailboxesProcedure: true,
	bffmailv1connect.DomainServiceListMailboxAliasesProcedure:  true,
	bffmailv1connect.DomainServiceListGroupsProcedure:          true,
	bffmailv1connect.DomainServiceListGroupMembersProcedure:    true,

	bffmailv1connect.PurchaseServiceListOffersProcedure:    true,
	bffmailv1connect.PurchaseServiceGetPurchaseProcedure:   true,
	bffmailv1connect.PurchaseServiceListPurchasesProcedure: true,

	// OzMail administrator reads: admin perimeter and the mail-admin role, no CSRF.
	bffmailv1connect.MailAdminServiceListPlansProcedure:          true,
	bffmailv1connect.MailAdminServiceListAdminMailboxesProcedure: true,
	bffmailv1connect.MailAdminServiceGetAdminMailboxProcedure:    true,
	bffmailv1connect.MailAdminServiceListDomainUsageProcedure:    true,
	bffmailv1connect.MailAdminServiceListHostedDomainsProcedure:  true,
	bffmailv1connect.MailAdminServiceListAdminDomainsProcedure:   true,
	bffmailv1connect.MailAdminServiceGetAdminDomainProcedure:     true,
	bffmailv1connect.MailAdminServiceListAuditLogsProcedure:      true,

	// Payment administrator reads: admin perimeter and the billing-admin role, no CSRF.
	bffbillingv1connect.BillingAdminServiceListPaymentsProcedure:  true,
	bffbillingv1connect.BillingAdminServiceGetPaymentProcedure:    true,
	bffbillingv1connect.BillingAdminServiceListAuditLogsProcedure: true,

	// Administrator reads. They still need the metro-admin role.
	bffmetrov1connect.AdminServiceListAdminCitiesProcedure:             true,
	bffmetrov1connect.AdminServiceListAdminRollingStocksProcedure:      true,
	bffmetrov1connect.AdminServiceListAdminLinesProcedure:              true,
	bffmetrov1connect.AdminServiceListAdminRollingStockTopicsProcedure: true,
	bffmetrov1connect.AdminServiceExportCatalogProcedure:               true,
	bffmetrov1connect.AdminServiceListAuditLogsProcedure:               true,
}

// RequiresWriteProtection reports whether Origin/CSRF must be validated for procedure.
func RequiresWriteProtection(procedure string) bool {
	if !strings.HasPrefix(procedure, "/bff.") {
		return false
	}
	return !readOnlyProcedures[procedure]
}
