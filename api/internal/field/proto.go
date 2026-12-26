package field

import authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"

var protos = map[Type]authv1.FieldType{
	Text:    authv1.FieldType_FIELD_TYPE_TEXT,
	Number:  authv1.FieldType_FIELD_TYPE_NUMBER,
	Boolean: authv1.FieldType_FIELD_TYPE_BOOLEAN,
	Choice:  authv1.FieldType_FIELD_TYPE_CHOICE,
	Date:    authv1.FieldType_FIELD_TYPE_DATE,
}

func (t Type) Proto() authv1.FieldType { return protos[t] }

func (t Type) Valid() bool { return protos[t] != authv1.FieldType_FIELD_TYPE_UNSPECIFIED }

// TypeFrom returns an empty type for one it doesn't know.
func TypeFrom(p authv1.FieldType) Type {
	for t, proto := range protos {
		if proto == p {
			return t
		}
	}
	return ""
}
