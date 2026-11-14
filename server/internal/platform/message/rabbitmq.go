// Package message owns the RabbitMQ transport. Payloads remain untrusted until
// the Go consumer checks their persisted outbox envelope.
package message

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const Exchange = "careerlab.events"
const Queue = "careerlab.notifications"
const RetryExchange = "careerlab.retry"
const RetryQueue = "careerlab.notifications.retry"
const DeadExchange = "careerlab.failed"
const DeadQueue = "careerlab.notifications.failed"

type Broker struct {
	Connection          *amqp.Connection
	Publisher, Consumer *amqp.Channel
	returns             <-chan amqp.Return
	confirms            <-chan amqp.Confirmation
	transport           net.Conn
}

func Connect(ctx context.Context, url string) (*Broker, error) {
	if !strings.HasPrefix(url, "amqp://") && !strings.HasPrefix(url, "amqps://") {
		return nil, fmt.Errorf("RabbitMQ URL must use amqp or amqps")
	}
	dialer := net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	var raw net.Conn
	var stopWatch func() bool
	defer func() {
		if stopWatch != nil {
			stopWatch()
		}
	}()
	conn, err := amqp.DialConfig(url, amqp.Config{Heartbeat: 10 * time.Second, Locale: "en_US", TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, Dial: func(network, address string) (net.Conn, error) {
		connection, err := dialer.DialContext(ctx, network, address)
		if err != nil {
			return nil, err
		}
		raw = connection
		// Context cancellation also interrupts AMQP/TLS handshakes and RPCs,
		// which do not themselves expose context-aware methods.
		stopWatch = context.AfterFunc(ctx, func() { _ = connection.Close() })
		return connection, nil
	}})
	if err != nil {
		return nil, errors.New("RabbitMQ connection unavailable")
	}
	b := &Broker{Connection: conn, transport: raw}
	fail := func(err error) (*Broker, error) { b.Close(); return nil, err }
	b.Publisher, err = conn.Channel()
	if err != nil {
		return fail(err)
	}
	b.Consumer, err = conn.Channel()
	if err != nil {
		return fail(err)
	}
	for _, exchange := range []string{Exchange, RetryExchange, DeadExchange} {
		if err = b.Publisher.ExchangeDeclare(exchange, "direct", true, false, false, false, nil); err != nil {
			return fail(err)
		}
	}
	queues := []struct {
		name, exchange, key string
		args                amqp.Table
	}{
		{Queue, Exchange, "notification", amqp.Table{"x-dead-letter-exchange": DeadExchange, "x-dead-letter-routing-key": "failed"}},
		{RetryQueue, RetryExchange, "retry", amqp.Table{"x-message-ttl": int32(5000), "x-dead-letter-exchange": Exchange, "x-dead-letter-routing-key": "notification"}},
		{DeadQueue, DeadExchange, "failed", nil},
	}
	for _, q := range queues {
		if _, err = b.Publisher.QueueDeclare(q.name, true, false, false, false, q.args); err != nil {
			return fail(err)
		}
		if err = b.Publisher.QueueBind(q.name, q.key, q.exchange, false, nil); err != nil {
			return fail(err)
		}
	}
	if err = b.Publisher.Confirm(false); err != nil {
		return fail(err)
	}
	b.returns = b.Publisher.NotifyReturn(make(chan amqp.Return, 1))
	b.confirms = b.Publisher.NotifyPublish(make(chan amqp.Confirmation, 1))
	if err = b.Consumer.Qos(4, 0, false); err != nil {
		return fail(err)
	}
	return b, nil
}

// Publish must be called serially for this channel. Mandatory return frames
// precede broker confirmation; confirmation alone does not prove routing.
func (b *Broker) Publish(ctx context.Context, exchange, key, id string, body []byte, attempt int32) error {
	stopWatch := context.AfterFunc(ctx, b.Abort)
	defer stopWatch()
	err := b.Publisher.PublishWithContext(ctx, exchange, key, true, false, amqp.Publishing{Headers: amqp.Table{"x-careerlab-attempt": attempt}, ContentType: "application/json", DeliveryMode: amqp.Persistent, MessageId: id, Timestamp: time.Now().UTC(), Body: body})
	if err != nil {
		return err
	}
	var returned *amqp.Return
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case r, ok := <-b.returns:
			if !ok {
				return errors.New("RabbitMQ return channel closed")
			}
			returned = &r
		case confirm, ok := <-b.confirms:
			if !ok {
				return errors.New("RabbitMQ confirm channel closed")
			}
			select {
			case r := <-b.returns:
				returned = &r
			default:
			}
			if returned != nil {
				return fmt.Errorf("RabbitMQ message unroutable: %d", returned.ReplyCode)
			}
			if !confirm.Ack {
				return errors.New("RabbitMQ negative publish acknowledgement")
			}
			return nil
		}
	}
}

func (b *Broker) Close() {
	b.Abort()
	if b.Consumer != nil {
		_ = b.Consumer.Close()
	}
	if b.Publisher != nil {
		_ = b.Publisher.Close()
	}
	if b.Connection != nil {
		_ = b.Connection.Close()
	}
}

// Abort closes the underlying socket without waiting for broker cooperation.
// Unacked deliveries will be redelivered; durable DB state owns the result.
func (b *Broker) Abort() {
	if b.transport != nil {
		_ = b.transport.Close()
	}
}
