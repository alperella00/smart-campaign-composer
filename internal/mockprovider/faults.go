package mockprovider

import (
	"crypto/sha256"
	"encoding/binary"
	"net/http"
	"time"
)

// Answer, mock'un bir isteğe vereceği cevaptır. Boş hali "kabul et, hemen cevap ver" demektir.
type Answer struct {
	Status     int           // 0 ise mesaj kabul edilir, değilse bu hata döner
	RetryAfter time.Duration // yalnızca 429 için
	AsDate     bool          // Retry-After saniye yerine HTTP tarihi olarak yazılır
	Delay      time.Duration // kabulden sonra cevap bu kadar bekletilir
	Drop       bool          // kabulden sonra cevap verilmeden bağlantı koparılır
}

// Plan, bir isteğe ne cevap verileceğini seçer. attempt 0'dan başlar. Uygulama FixedFaults
// kullanır; testler kendi planını verir, bu yüzden dışarı açık bir test adresi yoktur.
type Plan func(channel, recipient string, attempt int) Answer

// Worker'ın zaman aşımından kısa olmalı: yavaş cevap sonunda gelir.
const slowAnswer = 2 * time.Second

// FixedFaults hatayı kanal ve alıcıdan hesaplar; aynı kişi her kampanyada aynı hatayı
// görür (Karar 15). Özet (hash), birbirine benzeyen numaraları 0-99 arasına eşit dağıtır.
func FixedFaults(channel, recipient string, attempt int) Answer {
	hash := sha256.Sum256([]byte(channel + " " + recipient))
	roll := binary.BigEndian.Uint32(hash[:4]) % 100

	if roll < 1 {
		return Answer{Status: http.StatusBadRequest} // kalıcı ret, her denemede
	}
	if attempt > 0 {
		return Answer{}
	}
	switch {
	case roll < 9: // %8
		return Answer{
			Status:     http.StatusTooManyRequests,
			RetryAfter: time.Duration(1+hash[4]%3) * time.Second,
			AsDate:     hash[5]%2 == 0,
		}
	case roll < 14: // %5
		return Answer{Status: http.StatusInternalServerError}
	case roll < 19: // %5
		return Answer{Delay: slowAnswer}
	case roll < 21: // %2
		return Answer{Drop: true}
	}
	return Answer{}
}
