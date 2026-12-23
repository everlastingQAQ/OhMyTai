package main

func Example() {
	if err := run(); err != nil {
		panic(err)
	}
	// Output:
	// 2026-12-01 unified (60 min)
	//   site learn.example 40 min
	//   site video.example 15 min
	//   app Browser 5 min
	// 2026-12-01 apps (60 min)
	//   app Browser 60 min
}
