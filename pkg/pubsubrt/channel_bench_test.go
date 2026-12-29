package pubsubrt

import (
	"context"
	"testing"
)

// Compare the current write path with the same nonblocking send without
// synchronization. The baseline is only valid when Close cannot run concurrently.
func BenchmarkChannelWrite(b *testing.B) {
	for _, capacity := range []int{1, 1024} {
		name := "capacity=1"
		if capacity == 1024 {
			name = "capacity=1024"
		}
		b.Run(name, func(b *testing.B) {
			b.Run("locked", func(b *testing.B) {
				ch := newChannel[int]("bench", capacity, func(context.Context, Channel[int]) error { return nil })
				messages := ch.Messages()
				msg := Message[int]{NACK: func(NACKReason) {}}
				ctx := context.Background()
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if err := ch.write(ctx, msg); err != nil {
						b.Fatal(err)
					}
					<-messages
				}
			})
			b.Run("unlocked-baseline", func(b *testing.B) {
				messages := make(chan Message[int], capacity)
				msg := Message[int]{NACK: func(NACKReason) {}}
				ctx := context.Background()
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					select {
					case <-ctx.Done():
						b.Fatal(ctx.Err())
					case messages <- msg:
					default:
						b.Fatal("slow subscriber")
					}
					<-messages
				}
			})
		})
	}
}
