package worker_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"smart-campaign-composer/internal/api"
	"smart-campaign-composer/internal/dbtest"
	"smart-campaign-composer/internal/llm"
	"smart-campaign-composer/internal/mockprovider"
)

// İki worker'ın bilinen sayıda hata aldığı bir gönderimde /metrics tam o sayıları verir.
func TestMetricsOfTwoWorkers(t *testing.T) {
	const people = 60
	db, target := setup(t, people)
	// İlk denemede SMS'te 7 kişi 429, 4 kişi 500; email'de 3 kişi 429 alır. SMS'te 2 kişi hep reddedilir.
	sender, _ := mock(t, func(channel, to string, attempt int) mockprovider.Answer {
		person, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(to, "+90 "), "@example.com"))
		switch {
		case channel == "sms" && person > people-2:
			return mockprovider.Answer{Status: http.StatusBadRequest}
		case attempt > 0:
			return mockprovider.Answer{}
		case channel == "sms" && person <= 7, channel == "email" && person <= 3:
			return mockprovider.Answer{Status: http.StatusTooManyRequests}
		case channel == "sms" && person <= 11:
			return mockprovider.Answer{Status: http.StatusInternalServerError}
		}
		return mockprovider.Answer{}
	})
	run(t, db, sender, "worker-1", 8)
	run(t, dbtest.Pool(t, target), sender, "worker-2", 8)
	eventually(t, db, 20*time.Second, everythingFinished)
	if n := scan[int](t, db, "SELECT count(DISTINCT worker) FROM message_attempts"); n != 2 {
		t.Fatalf("%d worker çalıştı", n)
	}

	server := httptest.NewServer(api.New(t.Context(), db, llm.Mock{}).Handler())
	defer server.Close()
	res, err := http.Get(server.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		`composer_messages{channel="sms",status="sent"} 58`,
		`composer_messages{channel="sms",status="failed"} 2`,
		`composer_messages{channel="email",status="sent"} 60`,
		`composer_send_attempts_total{channel="sms",code="200"} 58`,
		`composer_send_attempts_total{channel="sms",code="400"} 2`,
		`composer_send_attempts_total{channel="sms",code="429"} 7`,
		`composer_send_attempts_total{channel="sms",code="500"} 4`,
		`composer_send_attempts_total{channel="email",code="429"} 3`,
		`composer_send_retries_total{channel="sms"} 11`,
		`composer_send_retries_total{channel="email"} 3`,
		`composer_send_requests_per_second{channel="sms"} 7.1`,
		`composer_send_requests_per_second{channel="email"} 6.3`,
		`composer_queue_oldest_age_seconds{channel="sms"} 0`,
	} {
		if !strings.Contains(string(body), "\n"+line+"\n") {
			t.Errorf("%q yok", line)
		}
	}
	if t.Failed() {
		t.Log(string(body))
	}
}
