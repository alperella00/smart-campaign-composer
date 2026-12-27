package llm

import (
	"errors"
	"sync"
	"time"
)

// statuses: ok ilk cevap kullanıldı, corrected ikinci istekle düzeldi, invalid düzelmedi,
// error Claude reddetti, yarıda kaldı veya ulaşılamadı.
var statuses = []string{"ok", "corrected", "invalid", "error"}

// Stat, aynı biçimde biten Claude işlerinin sayısı ve toplam süresidir. Bir iş, bir kitlenin
// veya bir kanal metninin tamamıdır; tekrarları, beklemeleri ve düzeltmesi içindedir.
type Stat struct {
	Status  string
	Count   int
	Seconds float64
}

// stats process'in hafızasındadır, api yeniden başlayınca sıfırlanır.
type stats struct {
	mu  sync.Mutex
	all map[string]Stat
}

func (s *stats) record(corrected bool, err error, took time.Duration) {
	status := "ok"
	var failure *Failure
	switch {
	case err == nil && corrected:
		status = "corrected"
	case err == nil:
	case !errors.As(err, &failure):
		return // Claude'un sonucu değil: tarayıcı kapandı veya kontrol veritabanına ulaşamadı
	case failure.Problem == Invalid, failure.Problem == Unenforced:
		status = "invalid"
	default:
		status = "error"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.all == nil {
		s.all = map[string]Stat{}
	}
	old := s.all[status]
	s.all[status] = Stat{Count: old.Count + 1, Seconds: old.Seconds + took.Seconds()}
}

// list her durumu döner; hiç yaşanmamış olan 0'dır.
func (s *stats) list() []Stat {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := make([]Stat, 0, len(statuses))
	for _, status := range statuses {
		stat := s.all[status]
		stat.Status = status
		list = append(list, stat)
	}
	return list
}

func (c *Client) Stats() []Stat { return c.stats.list() }

// Stats hep 0'dır: mock çalışırken Claude'a istek gitmez.
func (Mock) Stats() []Stat { return new(stats).list() }
