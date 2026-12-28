package config

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/go-viper/mapstructure/v2"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

const EnvPrefix = "TORCHWOOD"

// NewFlagSet 返回 server / worker 共享的配置旗标集。
//   - -c / --config：显式配置文件路径（缺省空，文件缺失硬失败）；
//   - --config-type：配置文件类型（缺省 yaml）；
//   - --config-dir：配置目录（缺省 ./configs，目录无配置文件时容忍纯 env 部署）；
//   - --log-level：日志级别（缺省空——非空默认会经 v.Set 写进 logging.level，
//     遮蔽配置文件与 TORCHWOOD_LOGGING_LEVEL；未传时回退配置文件，再回退 info）。
func NewFlagSet(name string) *pflag.FlagSet {
	f := pflag.NewFlagSet(name, pflag.ContinueOnError)
	f.StringP("config", "c", "", "config file path")
	f.String("config-type", "yaml", "config file type, default yaml")
	f.String("config-dir", "./configs", "config search directory")
	f.String("log-level", "", "log level, default info")
	return f
}

// Load 解析命令行参数并装载 viper 配置源（含 TORCHWOOD_* 环境变量覆盖绑定）。
// extraPaths 为追加的配置搜索目录。
func Load(f *pflag.FlagSet, args []string, extraPaths ...string) (*viper.Viper, error) {
	if f == nil {
		f = NewFlagSet("app")
	}
	if err := f.Parse(args); err != nil {
		return nil, err
	}
	v := viper.New()
	if err := ConfigureConfigSource(f, v, extraPaths...); err != nil {
		return nil, err
	}
	if err := v.BindPFlags(f); err != nil {
		return nil, fmt.Errorf("bind flags: %w", err)
	}
	// 显式 --log-level 翻译进规范键 logging.level（v.Set 优先级最高）；
	// 空值不写入，保证 YAML logging.level 与 TORCHWOOD_LOGGING_LEVEL 生效。
	if lv, _ := f.GetString("log-level"); strings.TrimSpace(lv) != "" {
		v.Set("logging.level", lv)
	}
	if err := v.ReadInConfig(); err != nil {
		var notFound viper.ConfigFileNotFoundError
		if !errors.As(err, &notFound) {
			return nil, fmt.Errorf("failed to read config: %w", err)
		}
	}
	return v, nil
}

// ConfigureConfigSource 配置 viper 的文件搜索路径与 TORCHWOOD_* 环境变量映射：
// "data.database.source" → "TORCHWOOD_DATA_DATABASE_SOURCE"（大小写不敏感由
// viper 内部小写键归一处理）。
func ConfigureConfigSource(f *pflag.FlagSet, v *viper.Viper, extraPaths ...string) error {
	if v == nil {
		return errors.New("viper instance is nil")
	}
	var configFile, configDir, configType string
	if f != nil {
		if f.Lookup("config") != nil {
			configFile, _ = f.GetString("config")
		}
		if f.Lookup("config-dir") != nil {
			configDir, _ = f.GetString("config-dir")
		}
		if f.Lookup("config-type") != nil {
			configType, _ = f.GetString("config-type")
		}
	}
	switch {
	case configFile != "":
		v.SetConfigFile(configFile)
	case configDir != "":
		v.AddConfigPath(configDir)
	default:
		// viper v1.17+ 不再隐式搜索 "."，未指定目录时显式补上工作目录。
		v.AddConfigPath(".")
	}
	for _, path := range extraPaths {
		if path != "" {
			v.AddConfigPath(path)
		}
	}
	if configType != "" {
		v.SetConfigType(configType)
	}

	v.SetEnvPrefix(EnvPrefix)
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_", "-", "_"))
	v.AutomaticEnv()
	return nil
}

// LogLevel 按 logging.level → log-level → log_level 顺序返回第一个非空日志
// 级别字符串，全部为空时返回 "info"。
func LogLevel(v *viper.Viper) string {
	if v != nil {
		for _, key := range []string{"logging.level", "log-level", "log_level"} {
			if s := strings.TrimSpace(v.GetString(key)); s != "" {
				return s
			}
		}
	}
	return "info"
}

// UnmarshalConfig 把 viper 配置解码到 AppConfig。AppConfig 为 proto 生成结构体
// （json tag、snake_case 键，含未导出 protoimpl 状态字段与 optional 指针字段），
// 因此采用结构体驱动的逐叶取值：按 tag 回退链（mapstructure → json → 小写字段名）
// 生成点分键路径后逐个 v.Get，确保仅在环境变量中设置的键（YAML 中不存在）也参与
// 解码；未识别的存量退役键自然被跳过（容忍不报错），optional bool 显式 false 也能
// 正确赋指针 presence。
func UnmarshalConfig(v *viper.Viper, out *AppConfig) error {
	if v == nil {
		return errors.New("viper instance is nil")
	}
	if out == nil {
		return errors.New("out AppConfig is nil")
	}
	tree := make(map[string]any)
	if err := collectEnvLeaves(reflect.TypeOf(out), "", v, tree); err != nil {
		return err
	}
	decoder, err := mapstructure.NewDecoder(&mapstructure.DecoderConfig{
		Result:           out,
		TagName:          "torchwood.field",
		WeaklyTypedInput: true,
		DecodeHook: mapstructure.ComposeDecodeHookFunc(
			mapstructure.StringToTimeDurationHookFunc(),
			stringToWeakSliceHookFunc(","),
		),
	})
	if err != nil {
		return err
	}
	return decoder.Decode(tree)
}

// collectEnvLeaves 递归枚举结构体导出字段的叶子配置键；proto 内嵌未导出状态
// 字段被 IsExported 跳过。无导出字段的结构体（如 time.Time）按叶子处理。
func collectEnvLeaves(t reflect.Type, prefix string, v *viper.Viper, tree map[string]any) error {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name, inline, remain := structKey(f)
		if name == "-" {
			continue
		}
		if inline {
			if err := collectEnvLeaves(f.Type, prefix, v, tree); err != nil {
				return err
			}
			continue
		}
		if remain {
			if val := v.Get(prefix); val != nil {
				decoded, err := decodeStructContainer(f.Type, val)
				if err != nil {
					return err
				}
				tree[f.Name] = decoded
			}
			continue
		}
		path := name
		if prefix != "" {
			path = prefix + "." + name
		}
		if ft := structElemType(f.Type); ft != nil && hasExportedFields(ft) {
			child := make(map[string]any)
			if err := collectEnvLeaves(f.Type, path, v, child); err != nil {
				return err
			}
			if len(child) > 0 {
				tree[f.Name] = child
			}
			continue
		}
		if val := v.Get(path); val != nil {
			decoded, err := decodeStructContainer(f.Type, val)
			if err != nil {
				return err
			}
			tree[f.Name] = decoded
		}
	}
	return nil
}

func decodeStructContainer(ft reflect.Type, raw any) (any, error) {
	var elem reflect.Type
	switch ft.Kind() {
	case reflect.Map, reflect.Slice:
		elem = ft.Elem()
	default:
		return raw, nil
	}
	if se := structElemType(elem); se == nil || !hasExportedFields(se) {
		return raw, nil
	}
	out := reflect.New(ft)
	dec, err := mapstructure.NewDecoder(&mapstructure.DecoderConfig{
		Result:           out.Interface(),
		TagName:          "json",
		WeaklyTypedInput: true,
		DecodeHook: mapstructure.ComposeDecodeHookFunc(
			mapstructure.StringToTimeDurationHookFunc(),
			stringToWeakSliceHookFunc(","),
		),
	})
	if err != nil {
		return nil, err
	}
	if err := dec.Decode(raw); err != nil {
		return nil, err
	}
	return out.Elem().Interface(), nil
}

func structElemType(t reflect.Type) reflect.Type {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil || t.Kind() != reflect.Struct {
		return nil
	}
	return t
}

func hasExportedFields(t reflect.Type) bool {
	for i := 0; i < t.NumField(); i++ {
		if t.Field(i).IsExported() {
			return true
		}
	}
	return false
}

func structKey(f reflect.StructField) (key string, inline, remain bool) {
	for _, tn := range []string{"mapstructure", "json"} {
		tag, ok := f.Tag.Lookup(tn)
		if !ok {
			continue
		}
		name, opt, _ := strings.Cut(tag, ",")
		if name == "-" {
			return "-", false, false
		}
		if name == "" {
			if opt == "remain" {
				return "", false, true
			}
			if opt == "squash" || f.Anonymous {
				return "", true, false
			}
			return strings.ToLower(f.Name), false, false
		}
		return name, false, false
	}
	if f.Anonymous {
		return "", true, false
	}
	return strings.ToLower(f.Name), false, false
}

func stringToWeakSliceHookFunc(sep string) mapstructure.DecodeHookFunc {
	return func(f reflect.Type, t reflect.Type, data any) (any, error) {
		if f.Kind() != reflect.String || t.Kind() != reflect.Slice {
			return data, nil
		}
		raw := data.(string)
		if raw == "" {
			return []string{}, nil
		}
		return strings.Split(raw, sep), nil
	}
}
