package dwmbar_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"dwmbar"
	"dwmbar/engine/v2"
)

// BenchmarkMergeGetters measures what merging itself costs: the getters do no work,
// so impl=concurrent can only lose here. The difference is the price of its goroutines,
// which slow getters have to win back. See BenchmarkThermals for real getters.
func BenchmarkMergeGetters(b *testing.B) {
	impls := []struct {
		name  string
		merge func(string, ...dwmbar.GetterKind) dwmbar.Getter
	}{
		{"sequential", dwmbar.MergeGetters},
		{"concurrent", dwmbar.MergeGettersConcurrent},
	}
	for _, n := range []int{1, 2, 4, 8} {
		getters := make([]dwmbar.GetterKind, n)
		for i := range getters {
			getters[i] = dwmbar.GetterKind{
				Kind:   dwmbar.KindFans,
				Getter: getterFakeFans([2]int{}, nil),
			}
		}
		for _, impl := range impls {
			b.Run(fmt.Sprintf("getters=%d/impl=%s", n, impl.name), func(b *testing.B) {
				b.ReportAllocs()
				g := impl.merge("|", getters...)
				for b.Loop() {
					g()
				}
			})
		}
	}
}

type fakeFans struct {
	value [2]int
}

type fakeTemps struct {
	value [4]int
}

func (f fakeFans) String() string {
	b := bytes.NewBufferString("fakeFans:")
	for i := range f.value {
		fmt.Fprintf(b, " %d", f.value[i])
	}
	return b.String()
}

func (f fakeTemps) String() string {
	b := bytes.NewBufferString("fakeTemps:")
	for i := range f.value {
		fmt.Fprintf(b, " %d", f.value[i])
	}
	return b.String()
}

func getterFakeFans(value [2]int, err error) func() (fmt.Stringer, error) {
	return func() (fmt.Stringer, error) {
		if err != nil {
			return nil, err
		}
		return fakeFans{value: value}, nil
	}
}

func getterFakeTemps(value [4]int, err error) func() (fmt.Stringer, error) {
	return func() (fmt.Stringer, error) {
		if err != nil {
			return nil, err
		}
		return fakeTemps{value: value}, nil
	}
}

func fakeEmit(v fmt.Stringer, err error) {
	if err != nil {
		fmt.Printf("%s\n", err.Error())
		return
	}
	fmt.Printf("%s\n", v.String())
}

func fakePoll(rounds int, g func() (fmt.Stringer, error)) engine.Provider {
	return func(ctx context.Context, emit engine.Emit) {
		for range rounds {
			emit(g())
		}
	}
}

func fakePollCtx(g func() (fmt.Stringer, error)) engine.Provider {
	return func(ctx context.Context, emit engine.Emit) {
		for {
			select {
			case <-ctx.Done():
				return
			default:
				emit(g())
			}
			time.Sleep(time.Millisecond * 400)
		}
	}
}

func TestDebugMergeFields(t *testing.T) {
	if testing.Short() {
		t.Skip("skip")
	}
	t.Run("try fakePoll", func(t *testing.T) {
		p1 := fakePoll(3, getterFakeTemps([4]int{}, nil))
		p1(t.Context(), fakeEmit)
		p2 := fakePoll(3, getterFakeFans([2]int{}, nil))
		p2(t.Context(), fakeEmit)
	})

	t.Run("try MergeGetters", func(t *testing.T) {
		fans := dwmbar.GetterKind{
			Kind:   dwmbar.KindFans,
			Getter: getterFakeFans([2]int{}, nil),
		}
		temps := dwmbar.GetterKind{
			Kind:   dwmbar.KindTemperatures,
			Getter: getterFakeTemps([4]int{1, 2, 3, 4}, nil),
		}
		g := dwmbar.MergeGetters("|", fans, temps)
		p := fakePoll(3, g)
		p(t.Context(), fakeEmit)
	})

	t.Run("try MergeGetters with error", func(t *testing.T) {
		fans := dwmbar.GetterKind{
			Kind:   dwmbar.KindFans,
			Getter: getterFakeFans([2]int{}, errors.New("errFans")),
		}
		temps := dwmbar.GetterKind{
			Kind:   dwmbar.KindTemperatures,
			Getter: getterFakeTemps([4]int{1, 2, 3, 4}, nil),
		}
		g := dwmbar.MergeGetters("|", fans, temps)
		p := fakePoll(3, g)
		p(t.Context(), fakeEmit)
	})
}

func TestDebugMergeFieldsLive(t *testing.T) {
	if testing.Short() {
		t.Skip("skip")
	}

	countFansErr := 0
	countTempsErr := 0

	fans := dwmbar.GetterKind{
		Kind: dwmbar.KindFans,
		Getter: func(startErr <-chan time.Time) dwmbar.Getter {
			return func() (fmt.Stringer, error) {
				select {
				case <-startErr:
					defer func() {
						countFansErr++
					}()
					return nil, fmt.Errorf("fansErr=%d", countFansErr)

				default:
					n := time.Now()
					return fakeFans{value: [2]int{n.Minute(), n.Second()}}, nil
				}
			}
		}(time.Tick(time.Second * 2)),
	}

	temps := dwmbar.GetterKind{
		Kind: dwmbar.KindTemperatures,
		Getter: func(startErr <-chan time.Time) dwmbar.Getter {
			return func() (fmt.Stringer, error) {
				select {
				case <-startErr:
					defer func() {
						countTempsErr++
					}()
					return nil, fmt.Errorf("tempsErr=%d", countTempsErr)

				default:
					n := time.Now()
					return fakeTemps{value: [4]int{n.Hour(), n.Minute(), n.Second(), n.Second() % 7}}, nil
				}
			}
		}(time.Tick(time.Second * 3)),
	}

	m := dwmbar.MergeGetters(" | ", fans, temps)
	p := fakePollCtx(m)
	ctx, cancel := context.WithCancel(t.Context())
	go p(ctx, fakeEmit)
	time.Sleep(time.Second * 5)
	cancel()
}
