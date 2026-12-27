package utils

import (
	"encoding/xml"
	"s3/internal/database"
	"time"
)

type CreateBucketRequest struct {
	XMLName xml.Name `xml:"CreateBucketConfiguration"`
}

type GetBucketLocationResponse struct {
	XMLName xml.Name `xml:"http://s3.amazonaws.com/doc/2006-03-01/ LocationConstraint"`
}

type CreateMultipartUploadResponse struct {
	XMLName  xml.Name `xml:"http://s3.amazonaws.com/doc/2006-03-01/ InitiateMultipartUploadResult"`
	Bucket   string   `xml:"Bucket"`
	Key      string   `xml:"Key"`
	UploadId string   `xml:"UploadId"`
}

type CompleteMultipartUploadRequest struct {
	XMLName xml.Name `xml:"CompleteMultipartUpload"`
	Parts   []struct {
		PartNumber int    `xml:"PartNumber"`
		ETag       string `xml:"ETag"`
	} `xml:"Part"`
}
type CompleteMultipartUploadResponse struct {
	XMLName  xml.Name `xml:"http://s3.amazonaws.com/doc/2006-03-01/ CompleteMultipartUploadResult"`
	Location string   `xml:"Location"`
	Bucket   string   `xml:"Bucket"`
	Key      string   `xml:"Key"`
	ETag     string   `xml:"ETag"`
}

type ObjectItemResponse struct {
	Key          string       `xml:"Key"`
	LastModified time.Time    `xml:"LastModified"`
	ETag         string       `xml:"ETag"`
	Size         int64        `xml:"Size"`
	Owner        *BucketOwner `xml:"Owner,omitempty"`
}

type CommonPrefixResponse struct {
	Prefix string `xml:"Prefix"`
}

type ListBucketResultV2Response struct {
	XMLName               xml.Name               `xml:"http://s3.amazonaws.com/doc/2006-03-01/ ListBucketResult"`
	Name                  string                 `xml:"Name"`
	Prefix                string                 `xml:"Prefix"`
	MaxKeys               int                    `xml:"MaxKeys"`
	KeyCount              int                    `xml:"KeyCount"`
	Delimiter             string                 `xml:"Delimiter,omitempty"`
	IsTruncated           bool                   `xml:"IsTruncated"`
	ContinuationToken     string                 `xml:"ContinuationToken,omitempty"`
	NextContinuationToken string                 `xml:"NextContinuationToken,omitempty"`
	NextMarker            string                 `xml:"NextMarker,omitempty"`
	StartAfter            string                 `xml:"StartAfter,omitempty"`
	Contents              []ObjectItemResponse   `xml:"Contents"`
	CommonPrefixes        []CommonPrefixResponse `xml:"CommonPrefixes,omitempty"`
}

type ListPartsResponse struct {
	XMLName              xml.Name                       `xml:"http://s3.amazonaws.com/doc/2006-03-01/ ListPartsResult"`
	Bucket               string                         `xml:"Bucket"`
	Key                  string                         `xml:"Key"`
	UploadId             string                         `xml:"UploadId"`
	PartNumberMarker     int                            `xml:"PartNumberMarker"`
	NextPartNumberMarker int                            `xml:"NextPartNumberMarker"`
	MaxParts             int                            `xml:"MaxParts"`
	IsTruncated          bool                           `xml:"IsTruncated"`
	Parts                []database.MultipartUploadPart `xml:"Part"`
}

type DeleteObjectsRequest struct {
	XMLName xml.Name       `xml:"Delete"`
	Quiet   bool           `xml:"Quiet"`
	Objects []DeleteObject `xml:"Object"`
}

type DeleteObject struct {
	Key              string `xml:"Key"`
	ETag             string `xml:"ETag,omitempty"`
	Size             *int64 `xml:"Size,omitempty"`
	VersionId        string `xml:"VersionId,omitempty"`
	LastModifiedTime string `xml:"LastModifiedTime,omitempty"`
}

type DeleteObjectsResponse struct {
	XMLName xml.Name        `xml:"http://s3.amazonaws.com/doc/2006-03-01/ DeleteResult"`
	Deleted []DeletedObject `xml:"Deleted,omitempty"`
	Errors  []DeleteError   `xml:"Error,omitempty"`
}

type DeletedObject struct {
	Key string `xml:"Key"`
}

type DeleteError struct {
	Key     string `xml:"Key"`
	Code    string `xml:"Code"`
	Message string `xml:"Message"`
}

type ListBucketsResponse struct {
	XMLName xml.Name    `xml:"http://s3.amazonaws.com/doc/2006-03-01/ ListAllMyBucketsResult"`
	Owner   BucketOwner `xml:"Owner"`
	Buckets BucketList  `xml:"Buckets"`
}

type BucketOwner struct {
	ID          string `xml:"ID"`
	DisplayName string `xml:"DisplayName"`
}

type BucketList struct {
	Buckets []BucketInfo `xml:"Bucket"`
}

type BucketInfo struct {
	Name         string `xml:"Name"`
	CreationDate string `xml:"CreationDate"`
	BucketRegion string `xml:"BucketRegion"`
}

const XSINamespace = "http://www.w3.org/2001/XMLSchema-instance"

type GetObjectAclResponse struct {
	XMLName xml.Name    `xml:"http://s3.amazonaws.com/doc/2006-03-01/ AccessControlPolicy"`
	Owner   BucketOwner `xml:"Owner"`
	Grants  []Grant     `xml:"AccessControlList>Grant"`
}

type Grant struct {
	Grantee    Grantee `xml:"Grantee"`
	Permission string  `xml:"Permission"`
}

type Grantee struct {
	Namespace string `xml:"xmlns:xsi,attr"`
	Type      string `xml:"xsi:type,attr"`
	ID        string `xml:"ID,omitempty"`
	URI       string `xml:"URI,omitempty"`
}
