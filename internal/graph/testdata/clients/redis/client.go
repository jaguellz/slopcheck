package redis

import "context"

type Client struct{}

func (*Client) MGet(context.Context, ...string) {}
