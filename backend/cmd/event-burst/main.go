// Command event-burst sends N random product events to Kafka as fast as possible.
// Use it to load-test the pricing engine's throughput (see SETUP.md, "Load testing").
//
//	go run ./backend/cmd/event-burst -n 20000
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/rand"
	"time"

	"dynamic-pricing-engine/backend/internal/catalog"
	"dynamic-pricing-engine/backend/internal/config"

	"github.com/IBM/sarama"
)

type productEvent struct {
	EventType string  `json:"event_type"`
	ProductID string  `json:"product_id"`
	UserID    string  `json:"user_id"`
	Timestamp int64   `json:"timestamp"`
	Price     float64 `json:"price"`
}

// Weighted toward views, like real traffic.
var eventTypes = []string{"view", "view", "view", "cart", "purchase"}

func main() {
	n := flag.Int("n", 20000, "number of events to send")
	flag.Parse()

	cfg, err := config.LoadEventProducerConfig()
	if err != nil {
		log.Fatalf("Invalid configuration: %v", err)
	}

	saramaCfg := sarama.NewConfig()
	saramaCfg.Producer.Return.Successes = true
	producer, err := sarama.NewAsyncProducer(cfg.KafkaBrokers, saramaCfg)
	if err != nil {
		log.Fatalf("Failed to start Kafka producer: %v", err)
	}

	ids := catalog.ProductIDs()
	start := time.Now()
	go func() {
		for i := 0; i < *n; i++ {
			id := ids[rand.Intn(len(ids))]
			price, _ := catalog.BasePrice(id)
			value, _ := json.Marshal(productEvent{
				EventType: eventTypes[rand.Intn(len(eventTypes))],
				ProductID: id,
				UserID:    fmt.Sprintf("U%d", rand.Intn(1000)),
				Timestamp: time.Now().UnixMilli(),
				Price:     price,
			})
			producer.Input() <- &sarama.ProducerMessage{Topic: cfg.ProductEventsTopic, Value: sarama.ByteEncoder(value)}
		}
	}()

	sent, failed := 0, 0
	for sent+failed < *n {
		select {
		case <-producer.Successes():
			sent++
		case <-producer.Errors():
			failed++
		}
	}
	if err := producer.Close(); err != nil {
		log.Printf("producer close: %v", err)
	}
	elapsed := time.Since(start)
	fmt.Printf("sent=%d errors=%d in %s (%.0f events/s)\n", sent, failed, elapsed, float64(sent)/elapsed.Seconds())
}
