// Bu dosyayı Go testi gerçek API'den yazar, elle değiştirme: make samples
import type { Samples } from './types'

export const replies: Samples = {
  "approved": {
    "body": {
      "approved_at": "2018-06-15T12:00:00Z",
      "campaign_id": 6,
      "email": 2,
      "sms": 2
    },
    "status": 200
  },
  "completed": {
    "body": {
      "approved_at": "2018-06-15T12:00:00Z",
      "brief": "İzmir'deki müşterilere %30 indirim",
      "email_body": "Merhaba {{first_name}},\n\nSana özel bir fırsatımız var.\n\n%30 indirimi kaçırma!",
      "email_source": "mock",
      "email_subject": "{{first_name}}, sana özel bir fırsatımız var",
      "generating": false,
      "id": 6,
      "messages": {
        "email": {
          "failed": 0,
          "queued": 0,
          "retry_wait": 0,
          "sending": 0,
          "sent": 2,
          "skipped": 0,
          "unknown": 0
        },
        "sms": {
          "failed": 0,
          "queued": 0,
          "retry_wait": 0,
          "sending": 0,
          "sent": 2,
          "skipped": 0,
          "unknown": 0
        }
      },
      "notice": "Mock LLM yalnızca aşağıdaki filtreleri anladı, brief'inle karşılaştır.",
      "paused": {},
      "previews": null,
      "problems": [],
      "reach": null,
      "rule": {
        "audience": "filtered",
        "conditions": [
          {
            "op": "in",
            "type": "city",
            "values": [
              "İzmir"
            ]
          }
        ]
      },
      "rule_source": "mock",
      "send_email": true,
      "send_sms": true,
      "sms_body": "Merhaba {{first_name}}, sana özel bir fırsatımız var. %30 indirimi kaçırma!",
      "sms_source": "mock",
      "status": "completed",
      "version": 3,
      "warnings": []
    },
    "status": 200
  },
  "created": {
    "body": {
      "approved_at": null,
      "brief": "İzmir'deki müşterilere %30 indirim",
      "email_body": "",
      "email_source": "",
      "email_subject": "",
      "generating": false,
      "id": 1,
      "notice": "Mock LLM yalnızca aşağıdaki filtreleri anladı, brief'inle karşılaştır.",
      "previews": {
        "email": {
          "example": {
            "city": "İzmir",
            "first_name": "Ayşe"
          },
          "longest": [
            {
              "city": "İzmir",
              "first_name": null
            }
          ]
        },
        "sms": {
          "example": {
            "city": "İzmir",
            "first_name": "Ayşe"
          },
          "longest": [
            {
              "city": "İzmir",
              "first_name": "Mehmet"
            }
          ]
        }
      },
      "problems": [
        "SMS boş",
        "Email konusu boş",
        "Email metni boş"
      ],
      "reach": {
        "email": 2,
        "everyone": false,
        "matched": 4,
        "sms": 2,
        "total": 5
      },
      "rule": {
        "audience": "filtered",
        "conditions": [
          {
            "op": "in",
            "type": "city",
            "values": [
              "İzmir"
            ]
          }
        ]
      },
      "rule_source": "mock",
      "send_email": true,
      "send_sms": true,
      "sms_body": "",
      "sms_source": "",
      "status": "draft",
      "version": 1,
      "warnings": []
    },
    "status": 200
  },
  "created_everyone": {
    "body": {
      "approved_at": null,
      "brief": "Herkese %30 indirim",
      "email_body": "",
      "email_source": "",
      "email_subject": "",
      "generating": false,
      "id": 2,
      "notice": "Mock LLM yalnızca aşağıdaki filtreleri anladı, brief'inle karşılaştır.",
      "previews": {
        "email": {
          "example": {
            "city": "İzmir",
            "first_name": "Ayşe"
          },
          "longest": [
            {
              "city": "İzmir",
              "first_name": null
            },
            {
              "city": "Ankara",
              "first_name": "Can"
            }
          ]
        },
        "sms": {
          "example": {
            "city": "İzmir",
            "first_name": "Ayşe"
          },
          "longest": [
            {
              "city": "İzmir",
              "first_name": "Mehmet"
            },
            {
              "city": "Ankara",
              "first_name": "Can"
            }
          ]
        }
      },
      "problems": [
        "SMS boş",
        "Email konusu boş",
        "Email metni boş"
      ],
      "reach": {
        "email": 3,
        "everyone": true,
        "matched": 5,
        "sms": 3,
        "total": 5
      },
      "rule": {
        "audience": "all",
        "conditions": []
      },
      "rule_source": "mock",
      "send_email": true,
      "send_sms": true,
      "sms_body": "",
      "sms_source": "",
      "status": "draft",
      "version": 1,
      "warnings": []
    },
    "status": 200
  },
  "created_with_every_condition": {
    "body": {
      "approved_at": null,
      "brief": "İzmir'deki müşterilere %30 indirim",
      "email_body": "",
      "email_source": "",
      "email_subject": "",
      "generating": false,
      "id": 3,
      "notice": "",
      "previews": {
        "email": {
          "example": null,
          "longest": []
        },
        "sms": {
          "example": null,
          "longest": []
        }
      },
      "problems": [
        "SMS boş",
        "Email konusu boş",
        "Email metni boş"
      ],
      "reach": {
        "email": 0,
        "everyone": false,
        "matched": 0,
        "sms": 0,
        "total": 5
      },
      "rule": {
        "audience": "filtered",
        "conditions": [
          {
            "op": "not_in",
            "type": "city",
            "values": [
              "Ankara"
            ]
          },
          {
            "count": 1,
            "event": "cart_add",
            "op": "at_least",
            "type": "event",
            "within_days": 30
          },
          {
            "count": 0,
            "event": "purchase",
            "op": "at_most",
            "type": "event",
            "within_days": 30
          },
          {
            "max": 25,
            "min": 18,
            "type": "age"
          },
          {
            "type": "gender",
            "value": "female"
          }
        ]
      },
      "rule_source": "claude-haiku-5-5",
      "send_email": true,
      "send_sms": true,
      "sms_body": "",
      "sms_source": "",
      "status": "draft",
      "version": 1,
      "warnings": []
    },
    "status": 200
  },
  "edited": {
    "body": {
      "approved_at": null,
      "brief": "%30 indirim hatırlat",
      "email_body": "{{first_name}}, sepetin bekliyor.",
      "email_source": "",
      "email_subject": "{{city}} için %30",
      "generating": false,
      "id": 4,
      "notice": "",
      "problems": [
        "SMS: bilinmeyen değişken {{kupon}}"
      ],
      "rule": {
        "audience": "filtered",
        "conditions": [
          {
            "op": "in",
            "type": "city",
            "values": [
              "İzmir"
            ]
          }
        ]
      },
      "rule_source": "",
      "send_email": true,
      "send_sms": true,
      "sms_body": "%50 indirim {{kupon}}",
      "sms_source": "human",
      "status": "draft",
      "version": 2,
      "warnings": [
        "Metindeki %50 indirim brief'te yok",
        "SMS'te %50, email'de %30 indirim yazıyor; ikisini de alan kişiler farklı indirim görür"
      ]
    },
    "status": 200
  },
  "fills": [
    {
      "length": 56,
      "person": {
        "city": "İzmir",
        "first_name": "Ayşe"
      },
      "template": "\n {{first_name}} 👋 Bu metin isimle başlıyor.\n{{first_name}}, {{city}} ve {{city}}!",
      "text": "\n Ayşe 👋 Bu metin isimle başlıyor.\nAyşe, İzmir ve İzmir!"
    },
    {
      "length": 84,
      "person": {
        "city": "İzmir",
        "first_name": null
      },
      "template": "\n {{first_name}} 👋 Bu metin isimle başlıyor.\n{{first_name}}, {{city}} ve {{city}}!",
      "text": "\n Değerli müşterimiz 👋 Bu metin isimle başlıyor.\nDeğerli müşterimiz, İzmir ve İzmir!"
    },
    {
      "length": 56,
      "person": {
        "city": "Ankara",
        "first_name": "Can"
      },
      "template": "\n {{first_name}} 👋 Bu metin isimle başlıyor.\n{{first_name}}, {{city}} ve {{city}}!",
      "text": "\n Can 👋 Bu metin isimle başlıyor.\nCan, Ankara ve Ankara!"
    },
    {
      "length": 25,
      "person": {
        "city": "İzmir",
        "first_name": "Ayşe"
      },
      "template": "{{first_name}}, {{city}} seni bekliyor",
      "text": "Ayşe, İzmir seni bekliyor"
    },
    {
      "length": 39,
      "person": {
        "city": "İzmir",
        "first_name": null
      },
      "template": "{{first_name}}, {{city}} seni bekliyor",
      "text": "Değerli müşterimiz, İzmir seni bekliyor"
    },
    {
      "length": 25,
      "person": {
        "city": "Ankara",
        "first_name": "Can"
      },
      "template": "{{first_name}}, {{city}} seni bekliyor",
      "text": "Can, Ankara seni bekliyor"
    },
    {
      "length": 43,
      "person": {
        "city": "İzmir",
        "first_name": "Ayşe"
      },
      "template": "Selam {{first_name}}, {{city}} mağazasında %30 indirim 🎉",
      "text": "Selam Ayşe, İzmir mağazasında %30 indirim 🎉"
    },
    {
      "length": 45,
      "person": {
        "city": "İzmir",
        "first_name": "Mehmet"
      },
      "template": "Selam {{first_name}}, {{city}} mağazasında %30 indirim 🎉",
      "text": "Selam Mehmet, İzmir mağazasında %30 indirim 🎉"
    },
    {
      "length": 43,
      "person": {
        "city": "Ankara",
        "first_name": "Can"
      },
      "template": "Selam {{first_name}}, {{city}} mağazasında %30 indirim 🎉",
      "text": "Selam Can, Ankara mağazasında %30 indirim 🎉"
    }
  ],
  "paused": {
    "body": {
      "approved_at": "2018-06-15T12:00:00Z",
      "brief": "İzmir'deki müşterilere %30 indirim",
      "email_body": "Merhaba {{first_name}},\n\nSana özel bir fırsatımız var.\n\n%30 indirimi kaçırma!",
      "email_source": "mock",
      "email_subject": "{{first_name}}, sana özel bir fırsatımız var",
      "generating": false,
      "id": 6,
      "messages": {
        "email": {
          "failed": 0,
          "queued": 2,
          "retry_wait": 0,
          "sending": 0,
          "sent": 0,
          "skipped": 0,
          "unknown": 0
        },
        "sms": {
          "failed": 0,
          "queued": 2,
          "retry_wait": 0,
          "sending": 0,
          "sent": 0,
          "skipped": 0,
          "unknown": 0
        }
      },
      "notice": "Mock LLM yalnızca aşağıdaki filtreleri anladı, brief'inle karşılaştır.",
      "paused": {
        "sms": {
          "reason": "Unauthorized",
          "until": "2100-01-01T00:00:00Z"
        }
      },
      "previews": null,
      "problems": [],
      "reach": null,
      "rule": {
        "audience": "filtered",
        "conditions": [
          {
            "op": "in",
            "type": "city",
            "values": [
              "İzmir"
            ]
          }
        ]
      },
      "rule_source": "mock",
      "send_email": true,
      "send_sms": true,
      "sms_body": "Merhaba {{first_name}}, sana özel bir fırsatımız var. %30 indirimi kaçırma!",
      "sms_source": "mock",
      "status": "sending",
      "version": 3,
      "warnings": []
    },
    "status": 200
  },
  "ready": {
    "body": {
      "approved_at": null,
      "brief": "İzmir'deki müşterilere %30 indirim",
      "email_body": "Merhaba {{first_name}},\n\nSana özel bir fırsatımız var.\n\n%30 indirimi kaçırma!",
      "email_source": "mock",
      "email_subject": "{{first_name}}, sana özel bir fırsatımız var",
      "generating": false,
      "id": 6,
      "messages": {
        "email": {
          "failed": 0,
          "queued": 0,
          "retry_wait": 0,
          "sending": 0,
          "sent": 0,
          "skipped": 0,
          "unknown": 0
        },
        "sms": {
          "failed": 0,
          "queued": 0,
          "retry_wait": 0,
          "sending": 0,
          "sent": 0,
          "skipped": 0,
          "unknown": 0
        }
      },
      "notice": "Mock LLM yalnızca aşağıdaki filtreleri anladı, brief'inle karşılaştır.",
      "paused": {},
      "previews": {
        "email": {
          "example": {
            "city": "İzmir",
            "first_name": "Ayşe"
          },
          "longest": [
            {
              "city": "İzmir",
              "first_name": null
            }
          ]
        },
        "sms": {
          "example": {
            "city": "İzmir",
            "first_name": "Ayşe"
          },
          "longest": [
            {
              "city": "İzmir",
              "first_name": "Mehmet"
            }
          ]
        }
      },
      "problems": [],
      "reach": {
        "email": 2,
        "everyone": false,
        "matched": 4,
        "sms": 2,
        "total": 5
      },
      "rule": {
        "audience": "filtered",
        "conditions": [
          {
            "op": "in",
            "type": "city",
            "values": [
              "İzmir"
            ]
          }
        ]
      },
      "rule_source": "mock",
      "send_email": true,
      "send_sms": true,
      "sms_body": "Merhaba {{first_name}}, sana özel bir fırsatımız var. %30 indirimi kaçırma!",
      "sms_source": "mock",
      "status": "draft",
      "version": 3,
      "warnings": []
    },
    "status": 200
  },
  "recent": {
    "body": {
      "campaigns": [
        {
          "approved_at": null,
          "brief": "%30 indirim hatırlat",
          "created_at": "2018-06-15T09:00:00Z",
          "email_sent": 0,
          "email_total": 0,
          "id": 9,
          "sms_sent": 0,
          "sms_total": 0,
          "status": "draft"
        },
        {
          "approved_at": null,
          "brief": "%30 indirim hatırlat",
          "created_at": "2018-06-15T09:00:00Z",
          "email_sent": 0,
          "email_total": 0,
          "id": 8,
          "sms_sent": 0,
          "sms_total": 0,
          "status": "draft"
        },
        {
          "approved_at": null,
          "brief": "%30 indirim hatırlat",
          "created_at": "2018-06-15T09:00:00Z",
          "email_sent": 0,
          "email_total": 0,
          "id": 7,
          "sms_sent": 0,
          "sms_total": 0,
          "status": "draft"
        },
        {
          "approved_at": "2018-06-15T12:00:00Z",
          "brief": "İzmir'deki müşterilere %30 indirim",
          "created_at": "2018-06-15T09:00:00Z",
          "email_sent": 2,
          "email_total": 2,
          "id": 6,
          "sms_sent": 2,
          "sms_total": 2,
          "status": "completed"
        },
        {
          "approved_at": null,
          "brief": "%30 indirim hatırlat",
          "created_at": "2018-06-15T09:00:00Z",
          "email_sent": 0,
          "email_total": 0,
          "id": 5,
          "sms_sent": 0,
          "sms_total": 0,
          "status": "draft"
        },
        {
          "approved_at": null,
          "brief": "%30 indirim hatırlat",
          "created_at": "2018-06-15T09:00:00Z",
          "email_sent": 0,
          "email_total": 0,
          "id": 4,
          "sms_sent": 0,
          "sms_total": 0,
          "status": "draft"
        },
        {
          "approved_at": null,
          "brief": "İzmir'deki müşterilere %30 indirim",
          "created_at": "2018-06-15T09:00:00Z",
          "email_sent": 0,
          "email_total": 0,
          "id": 3,
          "sms_sent": 0,
          "sms_total": 0,
          "status": "draft"
        },
        {
          "approved_at": null,
          "brief": "Herkese %30 indirim",
          "created_at": "2018-06-15T09:00:00Z",
          "email_sent": 0,
          "email_total": 0,
          "id": 2,
          "sms_sent": 0,
          "sms_total": 0,
          "status": "draft"
        },
        {
          "approved_at": null,
          "brief": "İzmir'deki müşterilere %30 indirim",
          "created_at": "2018-06-15T09:00:00Z",
          "email_sent": 0,
          "email_total": 0,
          "id": 1,
          "sms_sent": 0,
          "sms_total": 0,
          "status": "draft"
        }
      ]
    },
    "status": 200
  },
  "rejected": {
    "already_approved": {
      "body": {
        "code": "already_approved",
        "error": "Onaylanan kampanya değiştirilemez"
      },
      "status": 409
    },
    "bad_input": {
      "body": {
        "code": "bad_input",
        "error": "Brief boş"
      },
      "status": 422
    },
    "generating": {
      "body": {
        "code": "generating",
        "error": "Metin üretiliyor, bitmesini bekleyin"
      },
      "status": 409
    },
    "llm_unauthorized": {
      "body": {
        "code": "llm_unauthorized",
        "error": "Claude API key'i geçersiz veya yetkisiz, ANTHROPIC_API_KEY ayarını kontrol edin"
      },
      "status": 502
    },
    "llm_unavailable": {
      "body": {
        "code": "llm_unavailable",
        "error": "Claude şu an yoğun, biraz sonra tekrar deneyin"
      },
      "status": 503
    },
    "needs_clarification": {
      "body": {
        "code": "needs_clarification",
        "error": "Mock LLM \"VIP\" ifadesini kurala çeviremiyor. Bunu şehir, yaş, cinsiyet, sepet veya alışveriş koşulu olarak yazın, örneğin \"son 30 günde en az 3 alışveriş yapanlar\"."
      },
      "status": 422
    },
    "needs_confirm_all": {
      "body": {
        "code": "needs_confirm_all",
        "error": "Bu kural bütün kullanıcıları (5 kişi) seçiyor, ayrıca onaylanmalı"
      },
      "status": 409
    },
    "not_found": {
      "body": {
        "code": "not_found",
        "error": "Kampanya bulunamadı"
      },
      "status": 404
    },
    "not_ready": {
      "body": {
        "code": "not_ready",
        "error": "Kampanya onaya hazır değil",
        "problems": [
          "SMS: bilinmeyen değişken {{kupon}}"
        ]
      },
      "status": 422
    },
    "stale_version": {
      "body": {
        "code": "stale_version",
        "error": "Kampanya siz bakarken değişti, güncel halini görün"
      },
      "status": 409
    }
  },
  "sending": {
    "body": {
      "approved_at": "2018-06-15T12:00:00Z",
      "brief": "İzmir'deki müşterilere %30 indirim",
      "email_body": "Merhaba {{first_name}},\n\nSana özel bir fırsatımız var.\n\n%30 indirimi kaçırma!",
      "email_source": "mock",
      "email_subject": "{{first_name}}, sana özel bir fırsatımız var",
      "generating": false,
      "id": 6,
      "messages": {
        "email": {
          "failed": 0,
          "queued": 2,
          "retry_wait": 0,
          "sending": 0,
          "sent": 0,
          "skipped": 0,
          "unknown": 0
        },
        "sms": {
          "failed": 0,
          "queued": 2,
          "retry_wait": 0,
          "sending": 0,
          "sent": 0,
          "skipped": 0,
          "unknown": 0
        }
      },
      "notice": "Mock LLM yalnızca aşağıdaki filtreleri anladı, brief'inle karşılaştır.",
      "paused": {},
      "previews": null,
      "problems": [],
      "reach": null,
      "rule": {
        "audience": "filtered",
        "conditions": [
          {
            "op": "in",
            "type": "city",
            "values": [
              "İzmir"
            ]
          }
        ]
      },
      "rule_source": "mock",
      "send_email": true,
      "send_sms": true,
      "sms_body": "Merhaba {{first_name}}, sana özel bir fırsatımız var. %30 indirimi kaçırma!",
      "sms_source": "mock",
      "status": "sending",
      "version": 3,
      "warnings": []
    },
    "status": 200
  },
  "streams": {
    "corrected": "event: text\ndata: {\"field\":\"sms_body\",\"text\":\"Se\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"lam\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\" {{\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"kup\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"on}\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"}\"}\n\nevent: restart\ndata: {}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"Se\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"lam\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\" {{\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"fir\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"st_\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"nam\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"e}}\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\", %\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"30 \"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"ind\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"iri\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"m\"}\n\nevent: done\ndata: {\"id\":7,\"brief\":\"%30 indirim hatırlat\",\"rule\":{\"audience\":\"filtered\",\"conditions\":[{\"op\":\"in\",\"type\":\"city\",\"values\":[\"İzmir\"]}]},\"send_sms\":true,\"send_email\":true,\"sms_body\":\"Selam {{first_name}}, %30 indirim\",\"email_subject\":\"{{city}} için %30\",\"email_body\":\"{{first_name}}, sepetin bekliyor.\",\"rule_source\":\"\",\"sms_source\":\"claude-haiku-5-5\",\"email_source\":\"\",\"version\":2,\"status\":\"draft\",\"approved_at\":null,\"generating\":false,\"problems\":[],\"warnings\":[],\"notice\":\"\"}\n\n",
    "cut": "event: text\ndata: {\"field\":\"sms_body\",\"text\":\"Se\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"lam\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\" {{\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"fir\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"st_\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"nam\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"e}}\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\", %\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"30 \"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"ind\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"iri\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"m\"}\n\nevent: error\ndata: {\"code\":\"llm_interrupted\",\"error\":\"Metin yarıda kaldı ve kaydedilmedi. Yeniden üretebilirsiniz\"}\n\n",
    "email": "event: text\ndata: {\"field\":\"email_subject\",\"text\":\"{{first_name}}, \"}\n\nevent: text\ndata: {\"field\":\"email_subject\",\"text\":\"sana \"}\n\nevent: text\ndata: {\"field\":\"email_subject\",\"text\":\"özel \"}\n\nevent: text\ndata: {\"field\":\"email_subject\",\"text\":\"bir \"}\n\nevent: text\ndata: {\"field\":\"email_subject\",\"text\":\"fırsatımız \"}\n\nevent: text\ndata: {\"field\":\"email_subject\",\"text\":\"var\"}\n\nevent: text\ndata: {\"field\":\"email_body\",\"text\":\"Merhaba \"}\n\nevent: text\ndata: {\"field\":\"email_body\",\"text\":\"{{first_name}},\\n\\nSana \"}\n\nevent: text\ndata: {\"field\":\"email_body\",\"text\":\"özel \"}\n\nevent: text\ndata: {\"field\":\"email_body\",\"text\":\"bir \"}\n\nevent: text\ndata: {\"field\":\"email_body\",\"text\":\"fırsatımız \"}\n\nevent: text\ndata: {\"field\":\"email_body\",\"text\":\"var.\\n\\n%30 \"}\n\nevent: text\ndata: {\"field\":\"email_body\",\"text\":\"indirimi \"}\n\nevent: text\ndata: {\"field\":\"email_body\",\"text\":\"kaçırma!\"}\n\nevent: done\ndata: {\"id\":6,\"brief\":\"İzmir'deki müşterilere %30 indirim\",\"rule\":{\"audience\":\"filtered\",\"conditions\":[{\"op\":\"in\",\"type\":\"city\",\"values\":[\"İzmir\"]}]},\"send_sms\":true,\"send_email\":true,\"sms_body\":\"Merhaba {{first_name}}, sana özel bir fırsatımız var. %30 indirimi kaçırma!\",\"email_subject\":\"{{first_name}}, sana özel bir fırsatımız var\",\"email_body\":\"Merhaba {{first_name}},\\n\\nSana özel bir fırsatımız var.\\n\\n%30 indirimi kaçırma!\",\"rule_source\":\"mock\",\"sms_source\":\"mock\",\"email_source\":\"mock\",\"version\":3,\"status\":\"draft\",\"approved_at\":null,\"generating\":false,\"problems\":[],\"warnings\":[],\"notice\":\"Mock LLM yalnızca aşağıdaki filtreleri anladı, brief'inle karşılaştır.\"}\n\n",
    "invalid": "event: text\ndata: {\"field\":\"sms_body\",\"text\":\"Se\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"lam\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\" {{\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"kup\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"on}\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"}\"}\n\nevent: restart\ndata: {}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"Se\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"lam\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\" {{\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"kup\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"on}\"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"}\"}\n\nevent: error\ndata: {\"code\":\"llm_invalid\",\"error\":\"Claude'un metni kontrolden geçmedi ve kaydedilmedi. Yeniden üretin veya elle yazın\",\"problems\":[\"SMS: bilinmeyen değişken {{kupon}}\"]}\n\n",
    "sms": "event: text\ndata: {\"field\":\"sms_body\",\"text\":\"Merhaba \"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"{{first_name}}, \"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"sana \"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"özel \"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"bir \"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"fırsatımız \"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"var. \"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"%30 \"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"indirimi \"}\n\nevent: text\ndata: {\"field\":\"sms_body\",\"text\":\"kaçırma!\"}\n\nevent: done\ndata: {\"id\":6,\"brief\":\"İzmir'deki müşterilere %30 indirim\",\"rule\":{\"audience\":\"filtered\",\"conditions\":[{\"op\":\"in\",\"type\":\"city\",\"values\":[\"İzmir\"]}]},\"send_sms\":true,\"send_email\":true,\"sms_body\":\"Merhaba {{first_name}}, sana özel bir fırsatımız var. %30 indirimi kaçırma!\",\"email_subject\":\"\",\"email_body\":\"\",\"rule_source\":\"mock\",\"sms_source\":\"mock\",\"email_source\":\"\",\"version\":2,\"status\":\"draft\",\"approved_at\":null,\"generating\":false,\"problems\":[\"Email konusu boş\",\"Email metni boş\"],\"warnings\":[],\"notice\":\"Mock LLM yalnızca aşağıdaki filtreleri anladı, brief'inle karşılaştır.\"}\n\n"
  }
}
