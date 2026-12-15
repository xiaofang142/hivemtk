package repository

func NewCRMDictionaryRepository() *DictionaryRepository {
	return NewDictionaryRepository(GetDB())
}
