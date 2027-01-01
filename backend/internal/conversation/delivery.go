package conversation

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// ClaimPending takes the oldest message that is due to be sent, and returns ErrNotFound
// when there is none. Taking it pushes nextAttemptAt forward by lease: no other sender
// gets it meanwhile, and if this one dies the message becomes due again by itself.
func (r *Repo) ClaimPending(ctx context.Context, now time.Time, lease time.Duration) (Message, error) {
	filter := bson.D{
		{Key: "delivery.status", Value: DeliveryPending},
		{Key: "delivery.nextAttemptAt", Value: bson.D{{Key: "$lte", Value: now}}},
	}
	update := bson.D{
		{Key: "$inc", Value: bson.D{{Key: "delivery.attempts", Value: 1}}},
		{Key: "$set", Value: bson.D{{Key: "delivery.nextAttemptAt", Value: now.Add(lease)}}},
	}
	opts := options.FindOneAndUpdate().
		SetSort(bson.D{{Key: "createdAt", Value: 1}, {Key: "_id", Value: 1}}).
		SetReturnDocument(options.After)
	return r.findOneAndUpdate(ctx, filter, update, opts)
}

// CountPending counts the messages waiting to be sent, retries included.
func (r *Repo) CountPending(ctx context.Context) (int64, error) {
	return r.messages.CountDocuments(ctx, bson.D{{Key: "delivery.status", Value: DeliveryPending}},
		options.Count().SetHint("pending_delivery"))
}

// OldestPending is when the longest waiting of those messages was created, or ErrNotFound.
func (r *Repo) OldestPending(ctx context.Context) (time.Time, error) {
	m, err := r.findOne(ctx, bson.D{{Key: "delivery.status", Value: DeliveryPending}},
		options.FindOne().SetSort(bson.D{{Key: "createdAt", Value: 1}, {Key: "_id", Value: 1}}))
	return m.CreatedAt, err
}

// MarkSent, MarkFailed and ScheduleRetry record the result of one attempt. attempts is
// the value returned by ClaimPending: a sender that hung past its lease no longer
// matches, so it cannot overwrite a newer result.
func (r *Repo) MarkSent(ctx context.Context, id string, attempts int) error {
	return r.finish(ctx, id, attempts, bson.D{{Key: "delivery.status", Value: DeliverySent}})
}

func (r *Repo) MarkFailed(ctx context.Context, id string, attempts int, reason DeliveryError) error {
	return r.finish(ctx, id, attempts, bson.D{
		{Key: "delivery.status", Value: DeliveryFailed},
		{Key: "delivery.error", Value: reason},
	})
}

func (r *Repo) ScheduleRetry(ctx context.Context, id string, attempts int, at time.Time) error {
	return r.finish(ctx, id, attempts, bson.D{{Key: "delivery.nextAttemptAt", Value: at}})
}

func (r *Repo) finish(ctx context.Context, id string, attempts int, set bson.D) error {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return err
	}
	_, err = r.messages.UpdateOne(ctx, bson.D{
		{Key: "_id", Value: oid},
		{Key: "delivery.status", Value: DeliveryPending},
		{Key: "delivery.attempts", Value: attempts},
	}, bson.D{{Key: "$set", Value: set}})
	return err
}

// Retry puts a failed message of this ticket back in line, counting attempts from zero.
func (r *Repo) Retry(ctx context.Context, ticketID int64, messageID string, now time.Time) (Message, error) {
	oid, err := bson.ObjectIDFromHex(messageID)
	if err != nil {
		return Message{}, ErrNotFound
	}
	// ticketId is part of the filter so one ticket's URL cannot reach another's message.
	ofTicket := bson.D{{Key: "_id", Value: oid}, {Key: "ticketId", Value: ticketID}}
	filter := append(bson.D{{Key: "delivery.status", Value: DeliveryFailed}}, ofTicket...)
	update := bson.D{
		{Key: "$set", Value: bson.D{
			{Key: "delivery.status", Value: DeliveryPending},
			{Key: "delivery.attempts", Value: 0},
			{Key: "delivery.nextAttemptAt", Value: now},
		}},
		{Key: "$unset", Value: bson.D{{Key: "delivery.error", Value: ""}}},
	}
	m, err := r.findOneAndUpdate(ctx, filter, update, options.FindOneAndUpdate().SetReturnDocument(options.After))
	if !errors.Is(err, ErrNotFound) {
		return m, err
	}
	// Nothing matched: either there is no such message or it has not failed.
	if _, err := r.findOne(ctx, ofTicket); err != nil {
		return Message{}, err
	}
	return Message{}, ErrNotRetryable
}

// LatestInboundExternalID is the id of the customer's most recent message on the ticket.
func (r *Repo) LatestInboundExternalID(ctx context.Context, ticketID int64) (string, error) {
	var doc document
	err := r.messages.FindOne(ctx,
		bson.D{{Key: "ticketId", Value: ticketID}, {Key: "direction", Value: Inbound}},
		options.FindOne().SetSort(bson.D{{Key: "createdAt", Value: -1}, {Key: "_id", Value: -1}}),
	).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return "", ErrNotFound
	}
	return doc.ExternalID, err
}

func (r *Repo) findOneAndUpdate(ctx context.Context, filter, update bson.D, opts *options.FindOneAndUpdateOptionsBuilder) (Message, error) {
	var doc document
	err := r.messages.FindOneAndUpdate(ctx, filter, update, opts).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Message{}, ErrNotFound
	}
	if err != nil {
		return Message{}, err
	}
	return doc.message(), nil
}
