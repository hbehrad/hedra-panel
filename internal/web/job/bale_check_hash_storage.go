package job

import "github.com/mhsanaei/3x-ui/v3/internal/web/service/balebot"

// BaleCheckHashStorageJob periodically cleans up expired hash entries from the
// Bale bot's hash storage.
type BaleCheckHashStorageJob struct {
	balebotService balebot.Balebot
}

// NewBaleCheckHashStorageJob creates a new Bale hash storage cleanup job instance.
func NewBaleCheckHashStorageJob() *BaleCheckHashStorageJob {
	return new(BaleCheckHashStorageJob)
}

// Run removes expired hash entries from the Bale bot's hash storage.
func (j *BaleCheckHashStorageJob) Run() {
	storage := j.balebotService.GetHashStorage()
	if storage == nil {
		return
	}
	storage.RemoveExpiredHashes()
}
