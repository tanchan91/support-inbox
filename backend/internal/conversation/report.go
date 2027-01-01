package conversation

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// FirstResponseQuery selects the tickets created in [From, To).
type FirstResponseQuery struct {
	From, To time.Time
	// Channel limits Total and Days; Channels always lists every channel.
	Channel string
	// Timezone decides where a day starts, as an offset such as "+07:00".
	Timezone string
}

// FirstResponseStats sums up one group of tickets. The times are nil when nobody has been
// answered yet.
type FirstResponseStats struct {
	Tickets       int  `json:"tickets"`
	Answered      int  `json:"answered"`
	MedianSeconds *int `json:"medianSeconds"`
	P90Seconds    *int `json:"p90Seconds"`
}

type FirstResponse struct {
	Total FirstResponseStats
	// Days is keyed by "2006-01-02", the day the ticket was created. Days without tickets
	// are missing.
	Days     map[string]FirstResponseStats
	Channels map[string]FirstResponseStats
}

// FirstResponse measures how long customers waited for the first reply that was not
// refused by the channel.
func (r *Repo) FirstResponse(ctx context.Context, q FirstResponseQuery) (FirstResponse, error) {
	cur, err := r.messages.Aggregate(ctx, FirstResponsePipeline(q))
	if err != nil {
		return FirstResponse{}, err
	}
	var out []struct {
		Total, Days, Channels []statsDocument
	}
	if err := cur.All(ctx, &out); err != nil {
		return FirstResponse{}, err
	}
	result := FirstResponse{Days: map[string]FirstResponseStats{}, Channels: map[string]FirstResponseStats{}}
	// $facet always returns exactly one document.
	for _, d := range out[0].Total {
		result.Total = d.stats()
	}
	for _, d := range out[0].Days {
		result.Days[d.ID] = d.stats()
	}
	for _, d := range out[0].Channels {
		result.Channels[d.ID] = d.stats()
	}
	return result, nil
}

// FirstResponsePipeline is exported so a test can ask MongoDB how it runs. Each stage is
// explained in docs/reports.md.
func FirstResponsePipeline(q FirstResponseQuery) mongo.Pipeline {
	ofChannel := bson.D{}
	if q.Channel != "" {
		ofChannel = bson.D{{Key: "channel", Value: q.Channel}}
	}
	isReply := bson.D{{Key: "$and", Value: bson.A{
		bson.D{{Key: "$eq", Value: bson.A{"$direction", Outbound}}},
		bson.D{{Key: "$ne", Value: bson.A{"$delivery.status", DeliveryFailed}}},
	}}}
	day := bson.D{{Key: "$dateToString", Value: bson.D{
		{Key: "date", Value: "$createdAt"}, {Key: "format", Value: "%Y-%m-%d"}, {Key: "timezone", Value: q.Timezone},
	}}}

	return mongo.Pipeline{
		{{Key: "$match", Value: bson.D{{Key: "ticketCreatedAt", Value: bson.D{
			{Key: "$gte", Value: q.From}, {Key: "$lt", Value: q.To},
		}}}}},
		// One document per ticket. $min skips the messages that are not replies, so replyAt
		// is null when there is none.
		{{Key: "$group", Value: bson.D{
			{Key: "_id", Value: "$ticketId"},
			// The same on every message of a ticket, so any of them will do.
			{Key: "channel", Value: bson.D{{Key: "$first", Value: "$channel"}}},
			{Key: "createdAt", Value: bson.D{{Key: "$first", Value: "$ticketCreatedAt"}}},
			{Key: "replyAt", Value: bson.D{{Key: "$min", Value: bson.D{
				{Key: "$cond", Value: bson.A{isReply, "$createdAt", nil}},
			}}}},
		}}},
		// In milliseconds, and null when there is no reply.
		{{Key: "$set", Value: bson.D{{Key: "wait", Value: bson.D{{Key: "$subtract", Value: bson.A{"$replyAt", "$createdAt"}}}}}}},
		// Three groupings of the same tickets in one pass. The total cannot be worked out
		// from the days: medians do not add up.
		{{Key: "$facet", Value: bson.D{
			{Key: "total", Value: mongo.Pipeline{{{Key: "$match", Value: ofChannel}}, groupStats(nil)}},
			{Key: "days", Value: mongo.Pipeline{{{Key: "$match", Value: ofChannel}}, groupStats(day)}},
			{Key: "channels", Value: mongo.Pipeline{groupStats("$channel")}},
		}}},
	}
}

func groupStats(id any) bson.D {
	return bson.D{{Key: "$group", Value: bson.D{
		{Key: "_id", Value: id},
		{Key: "tickets", Value: bson.D{{Key: "$sum", Value: 1}}},
		{Key: "answered", Value: bson.D{{Key: "$sum", Value: bson.D{
			{Key: "$cond", Value: bson.A{bson.D{{Key: "$ne", Value: bson.A{"$wait", nil}}}, 1, 0}},
		}}}},
		// Ignores the null waits. "approximate" is the only method MongoDB has.
		{Key: "waits", Value: bson.D{{Key: "$percentile", Value: bson.D{
			{Key: "input", Value: "$wait"}, {Key: "p", Value: bson.A{0.5, 0.9}}, {Key: "method", Value: "approximate"},
		}}}},
	}}}
}

type statsDocument struct {
	ID       string     `bson:"_id"`
	Tickets  int        `bson:"tickets"`
	Answered int        `bson:"answered"`
	Waits    []*float64 `bson:"waits"` // milliseconds
}

func (d statsDocument) stats() FirstResponseStats {
	s := FirstResponseStats{Tickets: d.Tickets, Answered: d.Answered}
	if len(d.Waits) == 2 {
		s.MedianSeconds, s.P90Seconds = seconds(d.Waits[0]), seconds(d.Waits[1])
	}
	return s
}

func seconds(ms *float64) *int {
	if ms == nil {
		return nil
	}
	return new(int(*ms / 1000))
}

// TicketsWithoutCreatedAt returns the tickets that have messages without ticketCreatedAt.
func (r *Repo) TicketsWithoutCreatedAt(ctx context.Context) ([]int64, error) {
	// null also matches a missing field, and unlike $exists it can be answered by the index.
	cur, err := r.messages.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.D{{Key: "ticketCreatedAt", Value: nil}}}},
		{{Key: "$group", Value: bson.D{{Key: "_id", Value: "$ticketId"}}}},
	}, options.Aggregate().SetHint("first_response"))
	if err != nil {
		return nil, err
	}
	var docs []struct {
		ID int64 `bson:"_id"`
	}
	if err := cur.All(ctx, &docs); err != nil {
		return nil, err
	}
	ids := make([]int64, len(docs))
	for i, d := range docs {
		ids[i] = d.ID
	}
	return ids, nil
}

// SetTicketCreatedAt fills the field on the messages of these tickets that lack it.
func (r *Repo) SetTicketCreatedAt(ctx context.Context, times map[int64]time.Time) (int64, error) {
	if len(times) == 0 {
		return 0, nil
	}
	updates := make([]mongo.WriteModel, 0, len(times))
	for id, at := range times {
		updates = append(updates, mongo.NewUpdateManyModel().
			SetFilter(bson.D{{Key: "ticketId", Value: id}, {Key: "ticketCreatedAt", Value: nil}}).
			SetUpdate(bson.D{{Key: "$set", Value: bson.D{{Key: "ticketCreatedAt", Value: at}}}}))
	}
	result, err := r.messages.BulkWrite(ctx, updates, options.BulkWrite().SetOrdered(false))
	if err != nil {
		return 0, err
	}
	return result.ModifiedCount, nil
}
