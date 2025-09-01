package main

import (
	"context"
	"flag"
	"os"
	"path/filepath"
	"strings"

	"github.com/containerd/log"
	"github.com/containerd/nri/pkg/api"
	"github.com/containerd/nri/pkg/stub"
	"github.com/sirupsen/logrus"
)

var (
	pluginName string
	pluginIdx  string
	verbose    bool
	// 配置选项
	rootfsPath string
	rootfsType string
	rootfsOpts string
	err        error
)

// rootfsMountAdjuster 插件用于调整容器的rootfs挂载路径
type rootfsMountAdjuster struct {
	stub stub.Stub
	l    *logrus.Entry
}

// CreateContainer 在容器创建时调整rootfs挂载
func (p *rootfsMountAdjuster) CreateContainer(ctx context.Context, pod *api.PodSandbox, container *api.Container) (*api.ContainerAdjustment, []*api.ContainerUpdate, error) {
	p.l = p.l.WithField("pod", pod.Name).WithField("container", container.Name)
	log.G(ctx).Debug("create container")

	adjustment := &api.ContainerAdjustment{}
	updates := []*api.ContainerUpdate{}

	// 如果配置了rootfs路径，则调整挂载
	if rootfsPath != "" {
		if err := p.adjustRootfsMount(adjustment, container); err != nil {
			p.l.Errorf("failed to adjust rootfs mount: %v", err)
			return nil, nil, err
		}
		p.l.Infof("adjusted rootfs mount to: %s", rootfsPath)
	}

	return adjustment, updates, nil
}

// adjustRootfsMount 调整容器的rootfs挂载配置
func (p *rootfsMountAdjuster) adjustRootfsMount(adjustment *api.ContainerAdjustment, container *api.Container) error {
	// 移除现有的rootfs挂载（如果存在）
	p.removeExistingRootfsMount(adjustment)

	// 添加新的rootfs挂载
	mount := &api.Mount{
		Destination: "/",
		Source:      rootfsPath,
		Type:        p.getMountType(),
		Options:     p.getMountOptions(),
	}

	adjustment.Mounts = append(adjustment.Mounts, mount)
	return nil
}

// removeExistingRootfsMount 移除现有的rootfs挂载
func (p *rootfsMountAdjuster) removeExistingRootfsMount(adjustment *api.ContainerAdjustment) {
	// 标记现有的rootfs挂载为删除
	for _, mount := range adjustment.Mounts {
		if mount.Destination == "/" {
			// 标记为删除
			adjustment.Mounts = append(adjustment.Mounts, &api.Mount{
				Destination: mount.Destination,
				Source:      mount.Source,
				Type:        mount.Type,
				Options:     append(mount.Options, "remove"),
			})
		}
	}
}

// getMountType 获取挂载类型
func (p *rootfsMountAdjuster) getMountType() string {
	if rootfsType != "" {
		return rootfsType
	}
	// 默认使用bind挂载
	return "bind"
}

// getMountOptions 获取挂载选项
func (p *rootfsMountAdjuster) getMountOptions() []string {
	var options []string

	// 基本选项
	options = append(options, "rbind")

	// 如果指定了自定义选项，则添加
	if rootfsOpts != "" {
		customOpts := strings.Split(rootfsOpts, ",")
		for _, opt := range customOpts {
			opt = strings.TrimSpace(opt)
			if opt != "" {
				options = append(options, opt)
			}
		}
	}

	return options
}

// Configure 配置插件
func (p *rootfsMountAdjuster) Configure(ctx context.Context, req *api.ConfigureRequest) (*api.ConfigureResponse, error) {
	p.l.Info("plugin configured")
	return &api.ConfigureResponse{}, nil
}

// Synchronize 同步插件状态
func (p *rootfsMountAdjuster) Synchronize(ctx context.Context, req *api.SynchronizeRequest) (*api.SynchronizeResponse, error) {
	p.l.Info("plugin synchronized")
	return &api.SynchronizeResponse{}, nil
}

// Shutdown 关闭插件
func (p *rootfsMountAdjuster) Shutdown(ctx context.Context) (*api.Empty, error) {
	p.l.Info("plugin shutdown")
	return &api.Empty{}, nil
}

// UpdateContainer 更新容器
func (p *rootfsMountAdjuster) UpdateContainer(ctx context.Context, req *api.UpdateContainerRequest) (*api.UpdateContainerResponse, error) {
	p.l.Debug("update container")
	return &api.UpdateContainerResponse{}, nil
}

// StopContainer 停止容器
func (p *rootfsMountAdjuster) StopContainer(ctx context.Context, req *api.StopContainerRequest) (*api.StopContainerResponse, error) {
	p.l.Debug("stop container")
	return &api.StopContainerResponse{}, nil
}

// onClose 连接关闭时的回调
func (p *rootfsMountAdjuster) onClose() {
	log.G(context.Background()).Infof("Connection to the runtime lost, exiting...")
	os.Exit(1)
}

func main() {
	flag.StringVar(&pluginName, "name", "rootfs-mount-adjuster", "plugin name to register to NRI")
	flag.StringVar(&pluginIdx, "idx", "10", "plugin index to register to NRI")
	flag.BoolVar(&verbose, "verbose", false, "enable (more) verbose logging")
	flag.StringVar(&rootfsPath, "rootfs-path", "", "new rootfs mount path")
	flag.StringVar(&rootfsType, "rootfs-type", "bind", "rootfs mount type (bind, overlay, etc.)")
	flag.StringVar(&rootfsOpts, "rootfs-opts", "", "comma-separated mount options")
	flag.Parse()

	// 验证必需的参数
	if rootfsPath == "" {
		logrus.Fatal("rootfs-path is required")
	}

	// 验证路径是否存在
	if _, err := os.Stat(rootfsPath); os.IsNotExist(err) {
		logrus.Fatalf("rootfs path does not exist: %s", rootfsPath)
	}

	// 确保路径是绝对路径
	if !filepath.IsAbs(rootfsPath) {
		absPath, err := filepath.Abs(rootfsPath)
		if err != nil {
			logrus.Fatalf("failed to get absolute path: %v", err)
		}
		rootfsPath = absPath
	}

	l := logrus.StandardLogger()
	l.SetFormatter(&logrus.TextFormatter{
		PadLevelText: true,
	})

	ctx := log.WithLogger(context.Background(), l.WithField("name", pluginName).WithField("idx", pluginIdx))
	log.G(ctx).WithField("verbose", verbose).Info("starting rootfs mount adjuster plugin")

	if verbose {
		l.SetLevel(logrus.DebugLevel)
	}

	p := &rootfsMountAdjuster{l: log.G(ctx)}
	opts := []stub.Option{
		stub.WithOnClose(p.onClose),
	}
	if pluginName != "" {
		opts = append(opts, stub.WithPluginName(pluginName))
	}
	if pluginIdx != "" {
		opts = append(opts, stub.WithPluginIdx(pluginIdx))
	}

	if p.stub, err = stub.New(p, opts...); err != nil {
		log.G(ctx).Fatalf("failed to create plugin stub: %v", err)
	}

	if err = p.stub.Run(context.Background()); err != nil {
		log.G(ctx).Errorf("plugin exited (%v)", err)
		os.Exit(1)
	}
}
