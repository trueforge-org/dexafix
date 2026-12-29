package frontend

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// The server, e-mail and test e-mail forms of the Admin page. The backend validates and stores.

func (s *Frontend) adminSettingRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /admin/server", s.admin(s.adminSaveServerSettings))
	mux.HandleFunc("POST /admin/analytics", s.admin(s.adminSaveAnalytics))
	mux.HandleFunc("POST /admin/ads-txt", s.admin(s.adminSaveAdsTxt))
	mux.HandleFunc("POST /admin/smtp", s.admin(s.adminSaveSMTP))
	mux.HandleFunc("POST /admin/smtp/test", s.admin(s.adminTestSMTP))
	mux.HandleFunc("POST /admin/yow", s.admin(s.adminSaveYOW))
	mux.HandleFunc("POST /admin/wsm02", s.admin(s.adminSaveWSM02))
}

func (s *Frontend) adminSaveWSM02(w http.ResponseWriter, r *http.Request, _ models.User) {
	enabled := r.PostFormValue("wsm02_enabled") != ""
	host := r.PostFormValue("wsm02_host")
	liveTarget := r.PostFormValue("wsm02_live_target")
	offer := r.PostFormValue("wsm02_offer_updates") != ""
	origin := r.PostFormValue("wsm02_public_origin")
	var versions []apiclient.WSM02UpdateVersion
	for key := range r.PostForm {
		if rest, ok := strings.CutPrefix(key, "wsm02_update_"); ok {
			if n, err := strconv.Atoi(rest); err == nil {
				versions = append(versions, apiclient.WSM02UpdateVersion{Version: n, Enabled: true})
			}
		}
	}
	res, err := s.api.AdminSaveWSM02(r.Context(), apiclient.WSM02Settings{
		Enabled: enabled, Host: host, LiveTarget: liveTarget,
		OfferUpdates: offer, PublicOrigin: origin, Versions: versions,
	})
	s.adminDone(w, r, adminIntegrationsPath, res, err)
}

func (s *Frontend) adminSaveYOW(w http.ResponseWriter, r *http.Request, _ models.User) {
	res, err := s.api.AdminSaveYOW(r.Context(), apiclient.YOWForm{
		Enabled: r.PostFormValue("yow_enabled") != "", Host: r.PostFormValue("yow_host"),
		BindAddress: r.PostFormValue("yow_bind_address") != "", PublicOrigin: r.PostFormValue("yow_public_origin"),
		CertPEM: r.PostFormValue("yow_tls_cert"), KeyPEM: r.PostFormValue("yow_tls_key"), ClearCert: r.PostFormValue("yow_clear_cert") != "",
		DefaultCert: r.PostFormValue("yow_default_cert") != "",
	})
	s.adminDone(w, r, adminIntegrationsPath, res, err)
}

func (s *Frontend) adminSaveServerSettings(w http.ResponseWriter, r *http.Request, _ models.User) {
	res, err := s.api.AdminSaveServer(r.Context(), apiclient.ServerForm{
		BaseURL: r.PostFormValue("base_url"), TrustedProxies: r.PostFormValue("trusted_proxies"),
		ProxyProtocol: r.PostFormValue("proxy_protocol") != "", AllowPrivateProviders: r.PostFormValue("allow_private_providers") != "", AllowPrivateMail: r.PostFormValue("allow_private_mail") != "",
		AuditDays: r.PostFormValue("audit_retention_days"), KeyReminderDays: r.PostFormValue("key_reminder_days"), UnattributedDays: r.PostFormValue("unattributed_days"),
	})
	s.adminDone(w, r, adminServerPath, res, err)
}

func (s *Frontend) adminSaveAnalytics(w http.ResponseWriter, r *http.Request, _ models.User) {
	res, err := s.api.AdminSaveAnalytics(r.Context(), apiclient.Analytics{
		ScarfPixelID: r.PostFormValue("scarf_pixel_id"), GoogleAnalyticsID: r.PostFormValue("google_analytics_id"),
		AdSensePublisher: r.PostFormValue("adsense_publisher"),
	})
	s.adminDone(w, r, adminSitePath, res, err)
}

func (s *Frontend) adminSaveAdsTxt(w http.ResponseWriter, r *http.Request, _ models.User) {
	res, err := s.api.AdminSaveAdsTxt(r.Context(), r.PostFormValue("ads_txt"))
	s.adminDone(w, r, adminSitePath, res, err)
}

// adsTxt serves the administrator's ads.txt at the site root. It is public and needs no consent:
// it is a file for ad crawlers, and loads nothing in a visitor's browser.
func (s *Frontend) adsTxt(w http.ResponseWriter, r *http.Request) {
	text := s.cfg().adsTxt
	if text == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Write([]byte(text))
}

func (s *Frontend) adminSaveSMTP(w http.ResponseWriter, r *http.Request, _ models.User) {
	res, err := s.api.AdminSaveSMTP(r.Context(), apiclient.SMTPForm{
		Host: r.PostFormValue("host"), Port: r.PostFormValue("port"), Username: r.PostFormValue("username"),
		Password: r.PostFormValue("password"), From: r.PostFormValue("from"), TLS: r.PostFormValue("tls"),
		RemovePassword: r.PostFormValue("remove_password") != "",
	})
	s.adminDone(w, r, adminServerPath, res, err)
}

func (s *Frontend) adminTestSMTP(w http.ResponseWriter, r *http.Request, _ models.User) {
	res, err := s.api.AdminTestSMTP(r.Context())
	s.adminDone(w, r, adminServerPath, res, err)
}
