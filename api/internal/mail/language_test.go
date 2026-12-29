package mail

import (
	"strings"
	"testing"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/lang"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/testlabels"
)

func TestLabelFilesMatch(t *testing.T) {
	testlabels.Check(t, templateFS, labelsFormat)
}

// samples fills every template, so each one renders in every language.
var samples = map[string]any{
	TemplatePasswordReset: PasswordResetData{Name: "Hendra", OrgName: "Demo Vendor", Link: "https://helpdesk.example/reset", ExpiresIn: "1 jam"},
	TemplateInvite: InviteData{Name: "Hendra", OrgName: "Demo Vendor", InviterName: "Dewi", Role: "requester",
		ClientName: "Dinas Kominfo Jambi", Link: "https://helpdesk.example/invite", ExpiresIn: "7 hari"},
	TemplateTokenCreated: TokenCreatedData{Name: "Rina", OrgName: "Demo Vendor", TokenName: "Laptop", CanWrite: true,
		ExpiresOn: "28 Maret 2027", Link: "https://helpdesk.example/account/mcp"},
	TemplatePicBreach: PicBreachData{OrgName: "Demo Vendor", ClientName: "Dinas Kominfo Jambi", TicketKey: "HD-1", Title: "e-Office mati",
		Priority: "P0", PriorityName: "Kritis", ProjectName: "e-Office", TargetValue: 4, TargetUnit: "h", PassedAt: "14.02", TicketURL: "u"},
	TemplateDigest: DigestData{OrgName: "Demo Vendor", Daily: true, Count: 2, SettingsURL: "s", Tickets: []DigestTicket{{
		TicketKey: "HD-1", Title: "VPN", Priority: "P1", PriorityName: "Tinggi", ProjectName: "Jaringan", TicketURL: "u",
		Notices: []NoticeData{{Event: "comment", ActorName: "Hendra", Time: "09.12"}}}}},
	TemplateTicketUpdate: TicketUpdateData{OrgName: "Demo Vendor", Portal: true, Relation: RelationReported, TicketKey: "HD-1", Title: "VPN",
		Priority: "P1", PriorityName: "Tinggi", ProjectName: "Jaringan", TicketURL: "u", SettingsURL: "s",
		Main: NoticeData{Event: "uat_requested", Portal: true, ActorName: "Rina", StatusFrom: "in_progress", StatusTo: "in_uat"},
		UAT:  &UATData{ApproveURL: "a", RejectURL: "r", AutoApproveOn: "18 Nov"},
		SLA:  &SLALineData{TargetValue: 4, TargetUnit: "h", PauseWaiting: true, PauseUAT: true}},
}

func TestEveryEmailInIndonesian(t *testing.T) {
	want := map[string][]string{
		TemplatePasswordReset: {"Atur ulang kata sandi Demo Vendor", "berlaku selama 1 jam", "Buat kata sandi baru"},
		TemplateInvite:        {"Undangan ke helpdesk Demo Vendor", "Dewi mengundang Anda ke helpdesk Demo Vendor sebagai staf Dinas Kominfo Jambi."},
		TemplateTokenCreated:  {"Token akses baru untuk akun Demo Vendor Anda", "Baca dan tulis", "28 Maret 2027"},
		TemplatePicBreach:     {"[HD-1] Tiket P0 melewati target perbaikan: e-Office mati", "target perbaikan 4 jam", "Batas waktunya 14.02"},
		TemplateDigest:        {"Dukungan Demo Vendor: Ringkasan harian Anda", "2 pembaruan pada 1 tiket", "Hendra mengirim balasan (09.12)"},
		TemplateTicketUpdate: {"[HD-1] Siap Anda uji: VPN", "Dikerjakan → Siap Anda uji", "Apakah sekarang sudah berfungsi?",
			"Jika belum ada jawaban dari Anda, perbaikan otomatis disetujui pada 18 Nov.", "Anda menerima email ini sebagai pelapor HD-1.",
			"waktu menunggu balasan atau pengujian Anda tidak dihitung"},
	}
	for _, name := range Templates {
		msg, err := Render(lang.Indonesian, name, "hendra@example.test", "Hendra", samples[name])
		if err != nil {
			t.Fatal(err)
		}
		all := msg.Subject + "\n" + msg.Text
		for _, w := range want[name] {
			if !strings.Contains(all, w) {
				t.Errorf("%s lacks %q:\n%s", name, w, all)
			}
		}
		if !strings.Contains(msg.HTML, `<html lang="id">`) || strings.Contains(msg.Text+msg.HTML, noValue) {
			t.Errorf("%s html:\n%s", name, msg.HTML)
		}
		if en, err := Render(lang.English, name, "a@example.test", "A", samples[name]); err != nil || !strings.Contains(en.HTML, `<html lang="en">`) || en.Subject == msg.Subject {
			t.Errorf("%s in English: subject %q, err %v", name, en.Subject, err)
		}
	}
}
