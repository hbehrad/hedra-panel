package job

import (
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/balebot"
)

// BaleStatsNotifyJob sends periodic statistics reports via the Bale bot.
type BaleStatsNotifyJob struct {
	xrayService    service.XrayService
	balebotService balebot.Balebot
}

// NewBaleStatsNotifyJob creates a new Bale statistics notification job instance.
func NewBaleStatsNotifyJob() *BaleStatsNotifyJob {
	return new(BaleStatsNotifyJob)
}

// Run sends a statistics report via the Bale bot if Xray is running.
func (j *BaleStatsNotifyJob) Run() {
	if !j.xrayService.IsXrayRunning() {
		return
	}
	j.balebotService.SendReport()
}
